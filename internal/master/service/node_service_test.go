package service_test

import (
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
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

	// Updating without AgentService pointer must preserve the persisted value.
	updated, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		Name:       "multi-01",
		PublicHost: "m1-new.example.com",
	})
	if err != nil {
		t.Fatalf("UpdateNode preserve: %v", err)
	}
	if updated.AgentService != "mcui-agent-node2" {
		t.Fatalf("AgentService after partial update = %q, want mcui-agent-node2", updated.AgentService)
	}

	bad := "nginx"
	if _, err := ns.UpdateNode(created.Node.ID, service.UpdateNodeInput{
		AgentService: &bad,
	}); err == nil {
		t.Fatal("expected invalid AgentService to be rejected on UpdateNode")
	}

	// Explicitly clearing resets to default (empty string).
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
}
