package sub

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPhase4WeeklyResetSundayAndHostRuleVisibility(t *testing.T) {
	if got := formatResetPolicyLang("weekly", 7, false); !strings.Contains(got, "周日") {
		t.Fatalf("weekly day 7 zh = %q, want 周日", got)
	}
	if got := formatResetPolicyLang("weekly", 7, true); !strings.Contains(got, "Sun") {
		t.Fatalf("weekly day 7 en = %q, want Sun", got)
	}

	bundle := &SubscriptionBundle{
		Client: model.Client{Email: "u@example.com", SubID: "sub1", Enable: true},
		LinkItems: []ShareLinkItem{
			{NodeName: "n1", InboundRemark: "clash-only", Protocol: proto.ProtocolVLESS, Port: 443, ClashConfig: "- name: clash-only"},
		},
	}
	info := BuildSubscriptionInfoWithLang(bundle, "https://panel.example.com", "/sub", "", "en")
	if info.NodeCount != 1 || len(info.Nodes) != 1 || info.Nodes[0].ClashConfig == "" {
		t.Fatalf("expected Clash-only host rule node in HTML info, got %+v", info)
	}
}

func TestPhase4MieruHostRulePortOverrideAndSingboxShadowTLSFilter(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.AutoMigrate(&model.Node{}, &model.Inbound{}, &model.Client{}, &model.ClientInbound{}, &model.InboundHostRule{}, &model.SubscriptionProfile{}); err != nil {
		t.Fatal(err)
	}
	node := model.Node{Name: "hk", PublicHost: "origin.example.com", Enabled: true}
	gdb.Create(&node)
	ib := model.Inbound{
		NodeID:         node.ID,
		CoreType:       proto.CoreMita,
		Tag:            "mieru-1",
		Remark:         "HK-Mieru",
		Enable:         true,
		Port:           8443,
		Protocol:       proto.ProtocolMieru,
		Settings:       `{"portRange":"8443-8450"}`,
		StreamSettings: `{"network":"tcp"}`,
	}
	gdb.Create(&ib)
	cl := model.Client{Email: "alice", SubID: "sub-alice", Password: "pw", Enable: true}
	gdb.Create(&cl)
	gdb.Create(&model.ClientInbound{ClientID: cl.ID, InboundID: ib.ID})
	gdb.Create(&model.InboundHostRule{
		InboundID: ib.ID,
		Enable:    true,
		Address:   "cdn.example.com",
		Port:      2053,
	})

	svc := NewService(gdb)
	bundle, err := svc.BuildBySubID(cl.SubID)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Links) != 1 || !strings.Contains(bundle.Links[0], "port=2053") {
		t.Fatalf("expected Mieru share link port=2053, got %v", bundle.Links)
	}
	if len(bundle.LinkItems) != 1 || !strings.Contains(bundle.LinkItems[0].ClashConfig, "port: 2053") {
		t.Fatalf("expected Mieru Clash config port: 2053, got %+v", bundle.LinkItems)
	}

	// Verify skipping shadowsocks also removes its orphan shadowtls detour outbound.
	sbBundle := &SubscriptionBundle{
		SingboxItems: []map[string]any{
			{"type": "shadowsocks", "tag": "ss-1", "detour": "st-1"},
			{"type": "shadowtls", "tag": "st-1"},
			{"type": "vless", "tag": "vless-1"},
		},
	}
	raw, err := BuildSingboxConfig(sbBundle, map[string]bool{"shadowsocks": true})
	if err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, ob := range parsed.Outbounds {
		if ob["type"] == "shadowtls" {
			t.Fatalf("orphan shadowtls outbound remained when shadowsocks was skipped: %s", string(raw))
		}
	}
}
