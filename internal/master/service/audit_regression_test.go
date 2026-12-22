package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestExpiredClientsDisabledWithoutTraffic(t *testing.T) {
	gdb := openReleaseTestDB(t)
	node := model.Node{Name: "expiry-node", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	inbound := model.Inbound{NodeID: node.ID, CoreType: proto.CoreXray, Tag: "ss2022", Protocol: proto.ProtocolShadowsocks, Port: 12345}
	if err := gdb.Create(&inbound).Error; err != nil {
		t.Fatal(err)
	}
	clients := service.NewClientService(gdb, nil)
	now := time.Now().UnixMilli()
	for i, expiry := range []int64{now - 1, now, now + 60000, 0} {
		client := model.Client{Email: []string{"past", "due", "future", "unlimited"}[i], UUID: "11111111-1111-1111-1111-111111111111", SubID: []string{"past", "due", "future", "unlimited"}[i], Enable: true, ExpiryTime: expiry}
		if err := gdb.Create(&client).Error; err != nil {
			t.Fatal(err)
		}
		if err := gdb.Create(&model.ClientInbound{ClientID: client.ID, InboundID: inbound.ID}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := clients.DisableExpired(now); err != nil {
		t.Fatal(err)
	}
	if err := clients.DisableExpired(now); err != nil {
		t.Fatal(err)
	}
	var stored []model.Client
	if err := gdb.Order("id").Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	for i, client := range stored {
		if client.Enable != (i >= 2) {
			t.Errorf("client %s enabled=%v", client.Email, client.Enable)
		}
	}
	if err := gdb.First(&node, node.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !node.ConfigDirty {
		t.Fatal("expired client did not mark associated node dirty")
	}
}

func TestClientInputRejectsInvalidUUIDAndNegativeLimits(t *testing.T) {
	svc := service.NewClientService(openReleaseTestDB(t), nil)
	client, err := svc.CreateClient(context.Background(), service.ClientInput{Email: "valid"})
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []service.ClientInput{{UUID: "invalid"}, {TotalBytes: -1}, {ExpiryTime: -1}} {
		input.Email = "bad"
		if _, err := svc.CreateClient(context.Background(), input); err == nil {
			t.Fatal("invalid client created")
		}
		if _, err := svc.UpdateClient(context.Background(), client.ID, input); err == nil {
			t.Fatal("invalid client update accepted")
		}
	}
}

func TestCredentialPasswordLength(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "password")
	gdb := openReleaseTestDB(t)
	auth, err := service.NewAuthService(gdb)
	if err != nil {
		t.Fatal(err)
	}
	_, user, err := auth.Login("admin", "password")
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.ChangeCredentials(user.ID, "password", "", strings.Repeat("x", 73)); err == nil || !strings.Contains(err.Error(), "72 bytes") {
		t.Fatalf("password limit: %v", err)
	}
}

func TestUpdateNodeAndInboundPreserveConcurrentChanges(t *testing.T) {
	gdb := openReleaseTestDB(t)
	nodes := service.NewNodeService(gdb, nil, nil)
	created, err := nodes.CreateNode(service.CreateNodeInput{Name: "node-a", PublicHost: "a.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate concurrent enroll/report updating node fields after initial creation.
	if err := gdb.Model(&model.Node{}).Where("id = ?", created.Node.ID).Updates(map[string]any{
		"public_ipv4":  "203.0.113.5",
		"config_dirty": true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	publicHost := "b.example.com"
	remark := "updated"
	updatedNode, err := nodes.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		Name:       "node-a-renamed",
		PublicHost: &publicHost,
		Remark:     &remark,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updatedNode.PublicIPv4 != "203.0.113.5" || !updatedNode.ConfigDirty {
		t.Fatalf("UpdateNode overwrote concurrent telemetry/dirty state: %+v", updatedNode)
	}

	if err := gdb.Create(&model.NodeCore{NodeID: created.Node.ID, CoreType: proto.CoreXray, Installed: true, State: proto.CoreStopped}).Error; err != nil {
		t.Fatal(err)
	}
	inbounds := service.NewInboundService(gdb, nil)
	ib, err := inbounds.CreateInbound(context.Background(), service.InboundInput{
		NodeID:   created.Node.ID,
		CoreType: proto.CoreXray,
		Remark:   "ib-1",
		Port:     18901,
		Protocol: proto.ProtocolVLESS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Model(&model.Inbound{}).Where("id = ?", ib.ID).Updates(map[string]any{"up": 500, "down": 900}).Error; err != nil {
		t.Fatal(err)
	}
	updatedIb, err := inbounds.UpdateInbound(context.Background(), ib.ID, service.InboundInput{
		NodeID:   created.Node.ID,
		CoreType: proto.CoreXray,
		Remark:   "ib-1-edited",
		Port:     18902,
		Protocol: proto.ProtocolVLESS,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updatedIb.Up != 500 || updatedIb.Down != 900 {
		t.Fatalf("UpdateInbound overwrote traffic counters: up=%d down=%d", updatedIb.Up, updatedIb.Down)
	}
}

func TestCoreInstallRejectsInvalidVersion(t *testing.T) {
	gdb := openReleaseTestDB(t)
	node := model.Node{Name: "core-ver-node", OS: "linux", Arch: "amd64", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	svc := service.NewCoreService(gdb, nil)
	for _, badVer := range []string{
		"v1/../../evil",
		"v1.0.0?foo=bar",
		"v1.0.0#frag",
		"v1..0",
		"v1.0.0\\bad",
	} {
		if _, err := svc.InstallOnNode(context.Background(), node.ID, service.InstallNodeCoreInput{
			CoreType: proto.CoreXray,
			Version:  badVer,
		}); err == nil || !strings.Contains(err.Error(), "invalid core version") {
			t.Fatalf("expected invalid version %q to be rejected with version error, got: %v", badVer, err)
		}
	}
}
