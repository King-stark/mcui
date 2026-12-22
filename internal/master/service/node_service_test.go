package service_test

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
	"gorm.io/gorm"
)

func TestNodeService_EndToEnd(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	tunnels := tunnel.NewManager()
	wsHub := hub.New()
	ns := service.NewNodeService(gdb, tunnels, wsHub)

	enroll, err := ns.CreateNode(service.CreateNodeInput{
		Name:       "hk-bgp-01",
		PublicHost: "hk.example.com",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if enroll.EnrollToken == "" {
		t.Fatal("expected non-empty enroll token")
	}

	enrollResp, err := ns.Enroll(proto.EnrollRequest{
		EnrollToken: enroll.EnrollToken,
		Hostname:    "hk-node-vm",
		OS:          "linux",
		Arch:        "amd64",
	})
	if err != nil {
		t.Fatalf("Enroll: %v", err)
	}
	if enrollResp.NodeID != enroll.Node.ID {
		t.Fatalf("NodeID = %d, want %d", enrollResp.NodeID, enroll.Node.ID)
	}

	if _, err := ns.Enroll(proto.EnrollRequest{EnrollToken: enroll.EnrollToken}); err == nil {
		t.Fatal("expected consumed enroll token to be rejected on replay")
	}

	authed, err := ns.AuthenticateNodeToken("Bearer " + enrollResp.NodeToken)
	if err != nil {
		t.Fatalf("AuthenticateNodeToken: %v", err)
	}
	if authed.Name != "hk-bgp-01" {
		t.Fatalf("Name = %q, want hk-bgp-01", authed.Name)
	}

	_, err = ns.HandleAgentReport(authed.ID, proto.AgentReport{
		AgentVersion: "v0.1.0",
		System: proto.SystemMetrics{
			Hostname:   "hk-node-vm",
			OS:         "linux",
			Arch:       "amd64",
			PublicIPv4: "203.0.113.10",
			CPUPercent: 12.5,
		},
		Cores: []proto.CoreStatus{
			{CoreType: proto.CoreXray, Installed: false, State: proto.CoreUninstalled},
		},
	})
	if err != nil {
		t.Fatalf("HandleAgentReport: %v", err)
	}

	got, err := ns.GetNode(authed.ID)
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if got.PublicIPv4 != "203.0.113.10" {
		t.Fatalf("PublicIPv4 = %q, want 203.0.113.10", got.PublicIPv4)
	}
	if len(got.Cores) != 1 || got.Cores[0].State != proto.CoreUninstalled {
		t.Fatalf("Cores = %+v, want single uninstalled xray core", got.Cores)
	}
}

func TestNormalizeAgentService(t *testing.T) {
	for _, tc := range []struct {
		raw     string
		want    string
		wantErr bool
	}{
		{raw: "", want: ""},
		{raw: "   ", want: ""},
		{raw: "mcui-agent", want: ""},
		{raw: "mcui-agent-2", want: "mcui-agent-2"},
		{raw: "mcui-agent-hk_node-01", want: "mcui-agent-hk_node-01"},
		{raw: "sshd", wantErr: true},
		{raw: "node2", wantErr: true},
		{raw: "mcui-agent-", wantErr: true},
		{raw: "mcui-agent--bad", wantErr: true},
		{raw: "mcui-agent-Upper", wantErr: true},
		{raw: "mcui-agent-../evil", wantErr: true},
		{raw: "mcui-agent-a;id", wantErr: true},
		{raw: "mcui-agent-abcdefghijklmnopqrstuvwxyz01234567890", wantErr: true},
	} {
		got, err := service.NormalizeAgentService(tc.raw)
		if (err != nil) != tc.wantErr {
			t.Fatalf("NormalizeAgentService(%q) err = %v, wantErr %t", tc.raw, err, tc.wantErr)
		}
		if err == nil && got != tc.want {
			t.Fatalf("NormalizeAgentService(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestNodeService_AgentServicePersistence(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	ns := service.NewNodeService(gdb, tunnel.NewManager(), hub.New())

	if _, err := ns.CreateNode(service.CreateNodeInput{
		Name:         "bad-svc",
		AgentService: "sshd",
	}); err == nil {
		t.Fatal("expected invalid AgentService to be rejected on CreateNode")
	}

	created, err := ns.CreateNode(service.CreateNodeInput{
		Name:         "multi-01",
		PublicHost:   "m1.example.com",
		AgentService: "mcui-agent-node2",
	})
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	if created.Node.AgentService != "mcui-agent-node2" {
		t.Fatalf("AgentService = %q, want mcui-agent-node2", created.Node.AgentService)
	}

	// Updating without optional pointers must preserve omitted persisted fields.
	newHost := "m1-new.example.com"
	updated, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		Name:       "multi-01",
		PublicHost: &newHost,
	})
	if err != nil {
		t.Fatalf("UpdateNode preserve: %v", err)
	}
	if updated.AgentService != "mcui-agent-node2" {
		t.Fatalf("AgentService after partial update = %q, want mcui-agent-node2", updated.AgentService)
	}

	// Updating remark only preserves publicHost and agentService.
	remark := "rack-a"
	updatedRemark, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		Remark: &remark,
	})
	if err != nil {
		t.Fatalf("UpdateNode remark only: %v", err)
	}
	if updatedRemark.PublicHost != newHost || updatedRemark.Remark != remark || updatedRemark.AgentService != "mcui-agent-node2" {
		t.Fatalf("UpdateNode remark only overwrote fields: %+v", updatedRemark)
	}

	bad := "nginx"
	if _, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		AgentService: &bad,
	}); err == nil {
		t.Fatal("expected invalid AgentService to be rejected on UpdateNode")
	}

	// CAS update with stale expected value must fail with ErrAgentServiceConflict and leave row untouched.
	stale := ""
	if _, err := ns.SetAgentService(created.Node.ID, "mcui-agent-node3", &stale); !errors.Is(err, service.ErrAgentServiceConflict) {
		t.Fatalf("SetAgentService stale err = %v, want ErrAgentServiceConflict", err)
	}
	checkNode, err := ns.GetNode(created.Node.ID)
	if err != nil || checkNode.AgentService != "mcui-agent-node2" {
		t.Fatalf("node modified after CAS conflict: %+v err=%v", checkNode, err)
	}

	// Simulate concurrent telemetry/dirty update and ensure SetAgentService only updates agent_service.
	if err := gdb.Model(&model.Node{}).Where("id = ?", created.Node.ID).Updates(map[string]any{
		"public_ipv4":  "198.51.100.2",
		"config_dirty": true,
	}).Error; err != nil {
		t.Fatalf("seed concurrent node fields: %v", err)
	}
	expectedNode2 := "mcui-agent-node2"
	patched, err := ns.SetAgentService(created.Node.ID, "mcui-agent-node3", &expectedNode2)
	if err != nil {
		t.Fatalf("SetAgentService CAS success: %v", err)
	}
	if patched.AgentService != "mcui-agent-node3" || patched.PublicHost != newHost || patched.Remark != remark || patched.PublicIPv4 != "198.51.100.2" || !patched.ConfigDirty {
		t.Fatalf("SetAgentService unexpected node state: %+v", patched)
	}

	// Missing node returns ErrRecordNotFound rather than conflict.
	if _, err := ns.SetAgentService(99999, "mcui-agent-x", &expectedNode2); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("SetAgentService missing node err = %v, want ErrRecordNotFound", err)
	}

	// Explicitly clearing resets to default (empty string); "mcui-agent" matches default "" in CAS.
	empty := ""
	cleared, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		AgentService: &empty,
	})
	if err != nil {
		t.Fatalf("UpdateNode clear: %v", err)
	}
	if cleared.AgentService != "" {
		t.Fatalf("AgentService after clear = %q, want empty", cleared.AgentService)
	}
	defaultAlias := "mcui-agent"
	reSet, err := ns.SetAgentService(created.Node.ID, "mcui-agent-default-ok", &defaultAlias)
	if err != nil || reSet.AgentService != "mcui-agent-default-ok" {
		t.Fatalf("SetAgentService default alias CAS failed: %+v err=%v", reSet, err)
	}

	// Explicitly clearing publicHost/remark via empty string pointers still works.
	if clearedMeta, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		PublicHost: &empty,
		Remark:     &empty,
	}); err != nil || clearedMeta.PublicHost != "" || clearedMeta.Remark != "" || clearedMeta.AgentService != "mcui-agent-default-ok" {
		t.Fatalf("UpdateNode clear meta unexpected: %+v err=%v", clearedMeta, err)
	}
}
