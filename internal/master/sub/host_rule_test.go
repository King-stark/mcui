package sub

import (
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestHostRuleExpansionAndOrdering(t *testing.T) {
	gdb, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := gdb.AutoMigrate(&model.Node{}, &model.Inbound{}, &model.Client{}, &model.ClientInbound{}, &model.InboundHostRule{}, &model.SubscriptionProfile{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	node := model.Node{Name: "tokyo", PublicHost: "origin.example.com", Enabled: true}
	gdb.Create(&node)

	ib := model.Inbound{
		NodeID:         node.ID,
		CoreType:       proto.CoreXray,
		Tag:            "ib-1",
		Remark:         "JP-WS",
		Enable:         true,
		SortOrder:      10,
		Port:           8443,
		Protocol:       proto.ProtocolVLESS,
		Settings:       `{"decryption":"none"}`,
		StreamSettings: `{"network":"ws","security":"tls","wsSettings":{"path":"/origin","headers":{"Host":"origin.example.com"}},"tlsSettings":{"serverName":"origin.example.com"}}`,
	}
	gdb.Create(&ib)

	cl := model.Client{
		Email:  "bob@example.com",
		SubID:  "sub-bob-1",
		UUID:   "11111111-2222-3333-4444-555555555555",
		Flow:   "xtls-rprx-vision",
		Enable: true,
	}
	gdb.Create(&cl)
	gdb.Create(&model.ClientInbound{ClientID: cl.ID, InboundID: ib.ID, FlowOverride: "none"})

	// Attach two host rules (first has 3 addresses with mixed per-address ports, second excludes clash)
	gdb.Create(&model.InboundHostRule{
		InboundID:     ib.ID,
		Enable:        true,
		SortOrder:     0,
		Remark:        "CF-CDN",
		Address:       "cdn1.example.com:2053\n[2001:db8::1]:8443\ncdn2.example.com",
		Port:          443,
		Security:      "tls",
		SNI:           "sni.example.com",
		HostHeader:    "ws.example.com",
		Path:          "/edge",
		AllowInsecure: "true",
	})
	gdb.Create(&model.InboundHostRule{
		InboundID:       ib.ID,
		Enable:          true,
		SortOrder:       10,
		Remark:          "Relay-RawOnly",
		Address:         "relay.example.com",
		Port:            20001,
		Security:        "same",
		ExcludeSubTypes: "clash,singbox",
	})

	svc := NewService(gdb)
	bundle, err := svc.BuildBySubID(cl.SubID)
	if err != nil {
		t.Fatalf("build bundle: %v", err)
	}
	if len(bundle.Links) != 4 {
		t.Fatalf("expected 4 expanded raw links, got %d: %v", len(bundle.Links), bundle.Links)
	}
	if !strings.Contains(bundle.Links[0], "cdn1.example.com:2053") ||
		!strings.Contains(bundle.Links[0], "sni=sni.example.com") ||
		!strings.Contains(bundle.Links[0], "host=ws.example.com") ||
		!strings.Contains(bundle.Links[0], "path=%2Fedge") ||
		!strings.Contains(bundle.Links[0], "allowInsecure=1") ||
		strings.Contains(bundle.Links[0], "flow=") {
		t.Fatalf("unexpected overridden link[0]: %s", bundle.Links[0])
	}
	if !strings.Contains(bundle.Links[1], "[2001:db8::1]:8443") {
		t.Fatalf("expected IPv6 per-address port 8443 in link[1], got: %s", bundle.Links[1])
	}
	if !strings.Contains(bundle.Links[2], "cdn2.example.com:443") {
		t.Fatalf("expected fallback rule port 443 in link[2], got: %s", bundle.Links[2])
	}
	if len(bundle.LinkItems) != 4 || bundle.LinkItems[0].Port != 2053 || bundle.LinkItems[1].Port != 8443 || bundle.LinkItems[2].Port != 443 {
		t.Fatalf("unexpected LinkItems ports: %+v", bundle.LinkItems)
	}

	clashYAML := BuildClashYAML(bundle, nil)
	if strings.Contains(clashYAML, "Relay-RawOnly") {
		t.Fatalf("expected Relay-RawOnly excluded from Clash YAML")
	}
	if !strings.Contains(clashYAML, "cdn1.example.com") || !strings.Contains(clashYAML, "port: 2053") ||
		!strings.Contains(clashYAML, "port: 8443") || !strings.Contains(clashYAML, "port: 443") ||
		!strings.Contains(clashYAML, "skip-cert-verify: true") {
		t.Fatalf("expected CDN override with per-address ports in Clash YAML:\n%s", clashYAML)
	}

	withPreview, err := svc.BuildPreviewBySubID(cl.SubID, false)
	if err != nil {
		t.Fatal(err)
	}
	rows := withPreview.Preview.Rows
	if len(rows) != 4 || rows[0].Name != "CF-CDN #1-bob@example.com" || rows[0].Clash != "included" || rows[0].Singbox != "included" ||
		rows[3].Raw != "included" || rows[3].Clash != "excluded" || rows[3].Singbox != "excluded" {
		t.Fatalf("unexpected preview of expanded hosts: %+v", rows)
	}
	if bundle.Preview != nil || bundle.RawB64 != withPreview.RawB64 || clashYAML != BuildClashYAML(withPreview, nil) {
		t.Fatal("preview must not change subscription content")
	}

	infoEN := BuildSubscriptionInfoWithLang(bundle, "https://panel.example.com", "/sub", "", "en")
	if infoEN.StatusText != "Active" {
		t.Fatalf("expected English status text, got %q", infoEN.StatusText)
	}
	htmlEN, err := RenderSubscriptionHTMLWithLang(infoEN, "en")
	if err != nil || !strings.Contains(string(htmlEN), "Available Nodes") {
		t.Fatalf("expected English subscription HTML page, err=%v", err)
	}
}
