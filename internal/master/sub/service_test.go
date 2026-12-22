package sub_test

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestBuildBySubID_IncludesNodeMetadata(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "sub.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	nodeA := model.Node{Name: "uktest", PublicHost: "uk.example.com", NodeTokenHash: "token-hash-a", Enabled: true}
	nodeB := model.Node{Name: "tokyo-01", PublicIPv4: "203.0.113.8", PublicIPv6: "2001:db8::8", NodeTokenHash: "token-hash-b", Enabled: true}
	if err := gdb.Create(&nodeA).Error; err != nil {
		t.Fatalf("create nodeA: %v", err)
	}
	if err := gdb.Create(&nodeB).Error; err != nil {
		t.Fatalf("create nodeB: %v", err)
	}

	ibA := model.Inbound{
		NodeID:         nodeA.ID,
		CoreType:       proto.CoreXray,
		Tag:            "ib-a",
		Remark:         "Reality-443",
		Enable:         true,
		Listen:         "0.0.0.0",
		Port:           443,
		Protocol:       proto.ProtocolVLESS,
		Settings:       `{"decryption":"none"}`,
		StreamSettings: `{"network":"tcp","security":"reality"}`,
	}
	ibB := model.Inbound{
		NodeID:          nodeB.ID,
		CoreType:        proto.CoreXray,
		Tag:             "ib-b",
		Remark:          "Trojan-8443",
		Enable:          true,
		Listen:          "0.0.0.0",
		Port:            8443,
		Protocol:        proto.ProtocolTrojan,
		ConnectIPFamily: "ipv6",
		Settings:        `{}`,
		StreamSettings:  `{"network":"tcp","security":"tls"}`,
	}
	if err := gdb.Create(&ibA).Error; err != nil {
		t.Fatalf("create ibA: %v", err)
	}
	if err := gdb.Create(&ibB).Error; err != nil {
		t.Fatalf("create ibB: %v", err)
	}

	cl := model.Client{
		Email:    "alice@example.com",
		SubID:    "sub-alice",
		UUID:     "11111111-1111-4111-8111-111111111111",
		Password: "secret",
		Flow:     "xtls-rprx-vision",
		Enable:   true,
	}
	if err := gdb.Create(&cl).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	for _, ib := range []model.Inbound{ibA, ibB} {
		if err := gdb.Create(&model.ClientInbound{ClientID: cl.ID, InboundID: ib.ID}).Error; err != nil {
			t.Fatalf("bind inbound %d: %v", ib.ID, err)
		}
	}

	svc := sub.NewService(gdb)
	bundle, err := svc.BuildBySubID("sub-alice")
	if err != nil {
		t.Fatalf("BuildBySubID: %v", err)
	}
	if len(bundle.Links) != 2 || len(bundle.LinkItems) != 2 {
		t.Fatalf("links=%d linkItems=%d, want 2 each", len(bundle.Links), len(bundle.LinkItems))
	}

	if bundle.LinkItems[0].NodeName != "uktest" || bundle.LinkItems[0].NodeID != nodeA.ID || bundle.LinkItems[0].InboundID != ibA.ID {
		t.Fatalf("unexpected first item: %+v", bundle.LinkItems[0])
	}
	if bundle.LinkItems[0].InboundRemark != "Reality-443" || bundle.LinkItems[0].Port != 443 || bundle.LinkItems[0].Link != bundle.Links[0] {
		t.Fatalf("unexpected first item fields: %+v", bundle.LinkItems[0])
	}
	if !strings.HasPrefix(bundle.LinkItems[0].Link, fmt.Sprintf("vless://%s@uk.example.com:443", cl.UUID)) {
		t.Fatalf("unexpected first link: %q", bundle.LinkItems[0].Link)
	}
	for _, want := range []string{"- name: 'Reality-443-alice@example.com'", "type: vless", "server: uk.example.com", "port: 443", "flow: xtls-rprx-vision"} {
		if !strings.Contains(bundle.LinkItems[0].ClashConfig, want) {
			t.Fatalf("first ClashConfig missing %q:\n%s", want, bundle.LinkItems[0].ClashConfig)
		}
	}

	if bundle.LinkItems[1].NodeName != "tokyo-01" || bundle.LinkItems[1].NodeID != nodeB.ID || bundle.LinkItems[1].InboundID != ibB.ID {
		t.Fatalf("unexpected second item: %+v", bundle.LinkItems[1])
	}
	if bundle.LinkItems[1].InboundRemark != "Trojan-8443" || bundle.LinkItems[1].Port != 8443 || bundle.LinkItems[1].Link != bundle.Links[1] {
		t.Fatalf("unexpected second item fields: %+v", bundle.LinkItems[1])
	}
	if !strings.Contains(bundle.LinkItems[1].Link, "@[2001:db8::8]:8443") {
		t.Fatalf("expected IPv6 in second link: %q", bundle.LinkItems[1].Link)
	}
	parsedLink, err := url.Parse(bundle.LinkItems[1].Link)
	if err != nil {
		t.Fatalf("parse second share link: %v", err)
	}
	if parsedLink.Fragment != "[IPv6] tokyo-01-Trojan-8443-alice@example.com" {
		t.Fatalf("unexpected IPv6 share link name: %q", parsedLink.Fragment)
	}
	for _, want := range []string{"- name: '[IPv6] tokyo-01-Trojan-8443-alice@example.com'", "type: trojan", "server: '2001:db8::8'", "port: 8443", "password: 'secret'"} {
		if !strings.Contains(bundle.LinkItems[1].ClashConfig, want) {
			t.Fatalf("second ClashConfig missing %q:\n%s", want, bundle.LinkItems[1].ClashConfig)
		}
	}
	if err := gdb.Model(&ibB).Updates(map[string]any{"remark": ibA.Remark, "connect_ip_family": "ipv4"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, withNode := range []bool{false, true} {
		bundle, err := svc.BuildBySubID("sub-alice", withNode)
		if err != nil {
			t.Fatal(err)
		}
		first, _ := url.Parse(bundle.Links[0])
		second, _ := url.Parse(bundle.Links[1])
		admin, err := svc.BuildPreviewBySubID(cl.SubID, withNode)
		if err != nil {
			t.Fatal(err)
		}
		rows := admin.Preview.Rows
		if len(rows) != 2 || rows[0].Name != first.Fragment || rows[1].Name != second.Fragment {
			t.Fatalf("preview did not use final names: %+v", rows)
		}
		if first.Fragment == second.Fragment {
			t.Fatal("duplicate subscription names")
		}
		if withNode && (!strings.Contains(first.Fragment, nodeA.Name) || !strings.Contains(second.Fragment, nodeB.Name)) {
			t.Fatalf("missing node suffix: %q, %q", first.Fragment, second.Fragment)
		}
	}
}
