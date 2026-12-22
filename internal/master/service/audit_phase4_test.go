package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestPhase4DeleteNodeCleansAllRelatedTables(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "delnode.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	node := model.Node{Name: "node-del", Enabled: true}
	if err := gdb.Create(&node).Error; err != nil {
		t.Fatal(err)
	}
	ib := model.Inbound{NodeID: node.ID, CoreType: proto.CoreXray, Tag: "ib-del", Port: 10443, Protocol: proto.ProtocolVLESS, Settings: "{}", StreamSettings: "{}"}
	if err := gdb.Create(&ib).Error; err != nil {
		t.Fatal(err)
	}
	gdb.Create(&model.InboundHostRule{InboundID: ib.ID, Address: "cdn.example.com", Enable: true})
	gdb.Create(&model.RealityWatch{InboundID: ib.ID, Enabled: true, Spares: "[]"})
	gdb.Create(&model.NodeUptimeStat{NodeID: node.ID, BucketStart: 1000, OnlineSamples: 1, TotalSamples: 1})
	gdb.Create(&model.TrafficStat{EntityType: "node", EntityID: node.ID, BucketStart: 1000, Up: 10, Down: 20})
	cert := model.ManagedCertificate{ID: "b14e85ef-70b6-42ec-89ab-a96ee7366542", Domains: `["example.com"]`, NodeIDs: `[` + string(rune('0'+node.ID)) + `,99]`, Status: "active"}
	gdb.Create(&cert)

	svc := NewNodeService(gdb, nil, nil)
	if err := svc.DeleteNode(node.ID); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}

	var cnt int64
	gdb.Model(&model.InboundHostRule{}).Where("inbound_id = ?", ib.ID).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected InboundHostRule deleted, got %d", cnt)
	}
	gdb.Model(&model.RealityWatch{}).Where("inbound_id = ?", ib.ID).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected RealityWatch deleted, got %d", cnt)
	}
	gdb.Model(&model.NodeUptimeStat{}).Where("node_id = ?", node.ID).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected NodeUptimeStat deleted, got %d", cnt)
	}
	gdb.Model(&model.TrafficStat{}).Where("entity_type = ? AND entity_id = ?", "node", node.ID).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected TrafficStat deleted, got %d", cnt)
	}
	var updatedCert model.ManagedCertificate
	if err := gdb.First(&updatedCert, "id = ?", cert.ID).Error; err != nil {
		t.Fatal(err)
	}
	var ids []uint
	_ = json.Unmarshal([]byte(updatedCert.NodeIDs), &ids)
	if len(ids) != 1 || ids[0] != 99 {
		t.Fatalf("expected node_ids=[99], got %v", ids)
	}
}

func TestPhase4AgentUpdateTimeoutRecovery(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "upd.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	node := model.Node{Name: "n1", AgentVersion: "v1.0.0", Enabled: true}
	gdb.Create(&node)
	svc := NewAgentUpdateService(gdb, nil, nil, t.TempDir())
	svc.fetchedAt = time.Now()
	for _, viaReport := range []bool{false, true} {
		svc.nodeStates[node.ID] = nodeUpdateStatus{
			State:         "updating",
			TargetVersion: "v1.1.0",
			StartedAt:     time.Now().Add(-agentUpdateTimeout - time.Minute),
		}
		if viaReport {
			svc.RecordReport(node.ID, proto.AgentReport{AgentVersion: "v1.0.0"})
		}
		svc.EnrichNode(&node)
		if node.AgentUpdateState != "failed" || node.AgentUpdateError == "" {
			t.Fatalf("expected timeout, got %q: %q", node.AgentUpdateState, node.AgentUpdateError)
		}
		svc.RecordReport(node.ID, proto.AgentReport{AgentVersion: "v1.0.0"})
		if svc.nodeStates[node.ID].State != "failed" {
			t.Fatal("old version cleared failure")
		}
		svc.RecordReport(node.ID, proto.AgentReport{AgentVersion: "v1.1.0"})
		svc.EnrichNode(&node)
		if node.AgentUpdateState != "" || node.AgentUpdateError != "" {
			t.Fatalf("late report did not clear failure: %+v", svc.nodeStates[node.ID])
		}
	}
}

func TestPhase4ClientResetTrafficAndFlowValidation(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "cl.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	svc := NewClientService(gdb, nil)
	if _, err := svc.CreateClient(context.Background(), ClientInput{
		Email: "badflow@example.com",
		Flow:  "invalid-flow",
	}); err == nil {
		t.Fatal("expected invalid flow to be rejected")
	}

	expired := model.Client{
		Email:      "expired@example.com",
		SubID:      "sub-exp-1",
		UUID:       "11111111-2222-3333-4444-555555555555",
		Password:   "pw",
		ExpiryTime: time.Now().Add(-time.Hour).UnixMilli(),
		Up:         100,
		Down:       200,
		Enable:     false,
	}
	gdb.Create(&expired)
	gdb.Model(&model.Client{}).Where("id = ?", expired.ID).Update("enable", false)

	res, err := svc.ResetClientTraffic(context.Background(), expired.ID)
	if err != nil {
		t.Fatalf("ResetClientTraffic: %v", err)
	}
	if res.Enable {
		t.Fatal("ResetClientTraffic must not re-enable an expired client")
	}
}

func TestPhase4MieruCloneAndMoveUpdatesPortRange(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mieru.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	n1 := model.Node{Name: "n1", Enabled: true}
	n2 := model.Node{Name: "n2", Enabled: true}
	gdb.Create(&n1)
	gdb.Create(&n2)
	gdb.Create(&model.NodeCore{NodeID: n1.ID, CoreType: proto.CoreMita, Installed: true})
	gdb.Create(&model.NodeCore{NodeID: n2.ID, CoreType: proto.CoreMita, Installed: true})

	ibSvc := NewInboundService(gdb, nil)
	src, err := ibSvc.CreateInbound(context.Background(), InboundInput{
		NodeID:         n1.ID,
		CoreType:       proto.CoreMita,
		Port:           8443,
		Protocol:       proto.ProtocolMieru,
		Settings:       json.RawMessage(`{"portRange":"8443-8450"}`),
		StreamSettings: json.RawMessage(`{"network":"tcp"}`),
	})
	if err != nil {
		t.Fatalf("CreateInbound: %v", err)
	}
	cloned, err := ibSvc.CloneInbound(context.Background(), src.ID, CloneInboundInput{
		TargetNodeID: n2.ID,
		Port:         9443,
	})
	if err != nil {
		t.Fatalf("CloneInbound: %v", err)
	}
	var cs map[string]any
	_ = json.Unmarshal([]byte(cloned.Settings), &cs)
	if cs["portRange"] != "9443-9443" {
		t.Fatalf("cloned portRange = %v, want 9443-9443", cs["portRange"])
	}

	moved, err := ibSvc.MoveInbound(context.Background(), cloned.ID, MoveInboundInput{
		TargetNodeID: n1.ID,
		Port:         9555,
	})
	if err != nil {
		t.Fatalf("MoveInbound: %v", err)
	}
	var ms map[string]any
	_ = json.Unmarshal([]byte(moved.Settings), &ms)
	if ms["portRange"] != "9555-9555" {
		t.Fatalf("moved portRange = %v, want 9555-9555", ms["portRange"])
	}
}

func TestPhase4Import3xUIValidatesInboundCompatibility(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "dst.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	node := model.Node{Name: "n1", Enabled: true}
	gdb.Create(&node)

	srcPath := filepath.Join(t.TempDir(), "x-ui.db")
	srcDB, err := gorm.Open(sqlite.Open(srcPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	srcDB.Exec(`CREATE TABLE inbounds (id INTEGER PRIMARY KEY, up INTEGER, down INTEGER, remark TEXT, enable BOOLEAN, listen TEXT, port INTEGER, protocol TEXT, settings TEXT, stream_settings TEXT, tag TEXT, sniffing TEXT)`)
	srcDB.Exec(`CREATE TABLE client_traffics (inbound_id INTEGER, enable BOOLEAN, email TEXT, up INTEGER, down INTEGER, expiry_time INTEGER, total INTEGER, reset INTEGER)`)
	// VMess + REALITY is incompatible with sing-box and must be skipped.
	srcDB.Exec(`INSERT INTO inbounds VALUES (1,0,0,'bad-vmess',1,'0.0.0.0',443,'vmess','{}','{"security":"reality"}','tag1','')`)
	sqlSrc, _ := srcDB.DB()
	_ = sqlSrc.Close()

	raw, err := os.ReadFile(srcPath)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewBackupService(gdb, filepath.Dir(srcPath))
	rep, err := svc.Import3xUI(context.Background(), raw, node.ID, proto.CoreSingbox)
	if err != nil {
		t.Fatalf("Import3xUI: %v", err)
	}
	if rep.InboundsImported != 0 || rep.InboundsSkipped != 1 {
		t.Fatalf("expected incompatible VMess+REALITY inbound skipped, got %+v", rep)
	}
}
