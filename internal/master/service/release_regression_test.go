package service_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

type pauseClientReadKey struct{}

func openReleaseTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatalf("get SQL database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return gdb
}

func TestCreateDisabledClientAndInboundPersistDisabled(t *testing.T) {
	gdb := openReleaseTestDB(t)
	ctx := context.Background()
	disabled := false

	clients := service.NewClientService(gdb, nil)
	client, err := clients.CreateClient(ctx, service.ClientInput{
		Email:  "disabled@example.com",
		SubID:  "disabled-client",
		Enable: &disabled,
	})
	if err != nil {
		t.Fatalf("create disabled client: %v", err)
	}
	var storedClient model.Client
	if err := gdb.First(&storedClient, client.ID).Error; err != nil {
		t.Fatalf("load disabled client: %v", err)
	}
	if client.Enable || storedClient.Enable {
		t.Fatalf("client enable = response %v, database %v; want false", client.Enable, storedClient.Enable)
	}

	node := model.Node{Name: "disabled-inbound-node", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	if err := gdb.Create(&model.NodeCore{
		NodeID:    node.ID,
		CoreType:  proto.CoreXray,
		Installed: true,
		State:     proto.CoreStopped,
	}).Error; err != nil {
		t.Fatalf("create node core: %v", err)
	}
	inbounds := service.NewInboundService(gdb, nil)
	inbound, err := inbounds.CreateInbound(ctx, service.InboundInput{
		NodeID:   node.ID,
		CoreType: proto.CoreXray,
		Remark:   "disabled inbound",
		Enable:   &disabled,
		Port:     18881,
		Protocol: proto.ProtocolVLESS,
	})
	if err != nil {
		t.Fatalf("create disabled inbound: %v", err)
	}
	var storedInbound model.Inbound
	if err := gdb.First(&storedInbound, inbound.ID).Error; err != nil {
		t.Fatalf("load disabled inbound: %v", err)
	}
	if inbound.Enable || storedInbound.Enable {
		t.Fatalf("inbound enable = response %v, database %v; want false", inbound.Enable, storedInbound.Enable)
	}
}

func TestAdminClientEditPreservesConcurrentAgentTraffic(t *testing.T) {
	gdb := openReleaseTestDB(t)
	ctx := context.WithValue(context.Background(), pauseClientReadKey{}, true)

	node := model.Node{Name: "traffic-node", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	inbound := model.Inbound{
		NodeID:   node.ID,
		CoreType: proto.CoreXray,
		Tag:      "traffic-inbound",
		Remark:   "traffic inbound",
		Enable:   true,
		Listen:   "0.0.0.0",
		Port:     18882,
		Protocol: proto.ProtocolVLESS,
	}
	if err := gdb.Create(&inbound).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	clients := service.NewClientService(gdb, nil)
	client, err := clients.CreateClient(context.Background(), service.ClientInput{
		Email:      "traffic@example.com",
		SubID:      "traffic-client",
		TotalBytes: 100,
		Enable:     boolPointer(true),
		InboundIDs: []uint{inbound.ID},
	})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	if err := gdb.Model(&model.Client{}).Where("id = ?", client.ID).Updates(map[string]any{"up": 1, "down": 2}).Error; err != nil {
		t.Fatalf("seed traffic counters: %v", err)
	}

	paused := make(chan struct{})
	resume := make(chan struct{})
	callbackName := "release_regression_pause_client_read"
	if err := gdb.Callback().Query().After("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		if shouldPause, _ := tx.Statement.Context.Value(pauseClientReadKey{}).(bool); shouldPause {
			close(paused)
			<-resume
		}
	}); err != nil {
		t.Fatalf("register query callback: %v", err)
	}
	t.Cleanup(func() { _ = gdb.Callback().Query().Remove(callbackName) })

	type updateResult struct {
		client *model.Client
		err    error
	}
	updated := make(chan updateResult, 1)
	go func() {
		result, err := clients.UpdateClient(ctx, client.ID, service.ClientInput{
			Email:      "traffic@example.com",
			SubID:      "traffic-client",
			TotalBytes: 100,
			Comment:    "edited while report arrived",
			InboundIDs: []uint{inbound.ID},
			// The UI omits Enable unless the administrator changed the switch.
		})
		updated <- updateResult{client: result, err: err}
	}()
	select {
	case <-paused:
	case <-time.After(10 * time.Second):
		close(resume)
		t.Fatal("timed out waiting for the client read before the edit")
	}

	nodes := service.NewNodeService(gdb, nil, nil)
	if _, err := nodes.HandleAgentReport(node.ID, proto.AgentReport{
		UserTraffic: map[string]proto.TrafficCounter{
			"traffic@example.com": {Up: 1000},
		},
	}); err != nil {
		close(resume)
		t.Fatalf("apply agent report: %v", err)
	}
	close(resume)

	var result updateResult
	select {
	case result = <-updated:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for the client edit")
	}
	if result.err != nil {
		t.Fatalf("update client: %v", result.err)
	}
	var stored model.Client
	if err := gdb.First(&stored, client.ID).Error; err != nil {
		t.Fatalf("load updated client: %v", err)
	}
	if stored.Up != 1001 || stored.Down != 2 {
		t.Fatalf("traffic = up %d/down %d, want up 1001/down 2", stored.Up, stored.Down)
	}
	if stored.Enable || stored.DisableReason != "quota" {
		t.Fatal("client quota hold lost after concurrent edit")
	}
	if stored.Comment != "edited while report arrived" {
		t.Fatalf("comment = %q, want edit to be saved", stored.Comment)
	}
}

func TestMultiplePendingNodesAndRegisteredTokenUniqueness(t *testing.T) {
	gdb := openReleaseTestDB(t)
	nodes := service.NewNodeService(gdb, nil, nil)
	first, err := nodes.CreateNode(service.CreateNodeInput{Name: "pending-one"})
	if err != nil {
		t.Fatalf("create first pending node: %v", err)
	}
	second, err := nodes.CreateNode(service.CreateNodeInput{Name: "pending-two"})
	if err != nil {
		t.Fatalf("create second pending node: %v", err)
	}

	firstEnrollment, err := nodes.Enroll(proto.EnrollRequest{EnrollToken: first.EnrollToken})
	if err != nil {
		t.Fatalf("enroll first node: %v", err)
	}
	if _, err := nodes.Enroll(proto.EnrollRequest{EnrollToken: second.EnrollToken}); err != nil {
		t.Fatalf("enroll second node: %v", err)
	}
	firstTokenHash := crypto.SHA256Hex(firstEnrollment.NodeToken)
	update := gdb.Model(&model.Node{}).Where("id = ?", second.Node.ID).Update("node_token_hash", firstTokenHash)
	if update.Error == nil {
		t.Fatal("duplicate registered node token hash was accepted")
	}
}

func TestClientDeleteReportsPendingNodeSync(t *testing.T) {
	gdb := openReleaseTestDB(t)
	node := model.Node{Name: "offline-delete-node", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	inbound := model.Inbound{
		NodeID:   node.ID,
		CoreType: proto.CoreXray,
		Tag:      "offline-delete-inbound",
		Remark:   "offline delete inbound",
		Enable:   true,
		Listen:   "0.0.0.0",
		Port:     18883,
		Protocol: proto.ProtocolVLESS,
	}
	if err := gdb.Create(&inbound).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	reconcile := service.NewReconcileService(gdb, nil)
	clients := service.NewClientService(gdb, reconcile)
	client, err := clients.CreateClient(context.Background(), service.ClientInput{
		Email:      "offline@example.com",
		SubID:      "offline-client",
		Enable:     boolPointer(true),
		InboundIDs: []uint{inbound.ID},
	})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	if client.SyncStatus != "pending" || len(client.SyncErrors) == 0 {
		t.Fatalf("create sync status = %q, errors %v; want pending with a reason", client.SyncStatus, client.SyncErrors)
	}

	result, err := clients.DeleteClient(context.Background(), client.ID)
	if err != nil {
		t.Fatalf("delete client: %v", err)
	}
	if result.SyncStatus != "pending" || len(result.SyncErrors) == 0 {
		t.Fatalf("delete sync status = %q, errors %v; want pending with a reason", result.SyncStatus, result.SyncErrors)
	}
	var stored model.Client
	if err := gdb.First(&stored, client.ID).Error; err == nil {
		t.Fatal("client deletion was not persisted")
	}
}

func boolPointer(value bool) *bool { return &value }
