package sub_test

import (
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestSubscriptionPreviewOmissions(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "preview.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	create := func(value any) {
		t.Helper()
		if err := gdb.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	node := model.Node{Name: "edge", PublicIPv4: "192.0.2.1", Enabled: true}
	client := model.Client{Email: "test", SubID: "preview", Enable: true}
	create(&node)
	create(&client)
	for i, tag := range []string{"disabled", "missing", "xhttp", "override", "unbound"} {
		ib := model.Inbound{NodeID: node.ID, Tag: tag, Remark: tag, Port: 8000 + i, Enable: i != 0, Protocol: proto.ProtocolVLESS}
		switch tag {
		case "missing":
			ib.ConnectIPFamily = "ipv6"
		case "xhttp":
			ib.StreamSettings = `{"network":"xhttp"}`
		}
		create(&ib)
		if tag != "unbound" {
			create(&model.ClientInbound{ClientID: client.ID, InboundID: ib.ID})
		}
		if tag == "override" {
			create(&model.InboundHostRule{InboundID: ib.ID, Enable: true, Address: "bad:99999,valid.example", ExcludeSubTypes: "raw,clash,singbox"})
		}
	}
	svc := sub.NewService(gdb)
	build := func() *sub.SubscriptionBundle {
		t.Helper()
		b, err := svc.BuildPreviewBySubID(client.SubID, false)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	bundle := build()
	rows := bundle.Preview.Rows
	if len(rows) != 5 || rows[0].Raw != "inbound_disabled" || rows[1].Raw != "missing_address" ||
		rows[2].Raw != "included" || rows[2].Clash != "unsupported" || rows[2].Singbox != "unsupported" ||
		rows[3].Raw != "invalid_host_rule" || rows[4].Raw != "excluded" || len(bundle.LinkItems) != 1 {
		t.Fatalf("unexpected preview: %+v", rows)
	}
	if err := gdb.Model(&node).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if b := build(); len(b.LinkItems) != 0 || b.Preview.Rows[1].Raw != "node_unavailable" {
		t.Fatalf("disabled node: %+v", b.Preview)
	}
	for status, fields := range map[string]map[string]any{
		"disabled":  {"enable": false},
		"expired":   {"enable": true, "expiry_time": 1},
		"exhausted": {"enable": true, "expiry_time": 0, "total_bytes": 1, "up": 1},
	} {
		if err := gdb.Model(&client).Updates(fields).Error; err != nil {
			t.Fatal(err)
		}
		if b := build(); b.Preview.Status != status || len(b.Preview.Rows) != 0 || len(b.LinkItems) != 0 {
			t.Fatalf("expected %s without rows, got %+v", status, b.Preview)
		}
	}
}
