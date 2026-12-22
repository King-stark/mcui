package service_test

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
)

func TestTsubasaBindings(t *testing.T) {
	gdb := openReleaseTestDB(t)
	ctx := t.Context()
	for i := uint(1); i <= 3; i++ {
		node := model.Node{ID: i, Name: fmt.Sprintf("node-%d", i), Enabled: true, Cores: []model.NodeCore{
			{CoreType: proto.CoreTsubasa, Installed: true}, {CoreType: proto.CoreXray, Installed: true},
		}}
		if err := gdb.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	ibs := service.NewInboundService(gdb, nil)
	clients := service.NewClientService(gdb, nil)
	in := service.InboundInput{NodeID: 1, Port: 15300, CoreType: proto.CoreTsubasa, Protocol: proto.ProtocolTsubasa, Settings: json.RawMessage(`{"portEnd":15307}`)}
	ib, err := ibs.CreateInbound(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ibs.CreateInbound(ctx, service.InboundInput{NodeID: 1, Port: 15307, Protocol: proto.ProtocolVLESS}); err == nil {
		t.Fatal("reserved UDP range reused")
	}
	if _, err = ibs.CloneInbound(ctx, ib.ID, service.CloneInboundInput{Port: 17000}); err == nil {
		t.Fatal("second instance allowed")
	}
	ids := []uint{ib.ID}
	add := func(email, pw string) *model.Client {
		t.Helper()
		cl, err := clients.CreateClient(ctx, service.ClientInput{Email: email, Password: pw, InboundIDs: ids})
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	a, b := add("a", "first"), add("b", "second")
	if a.TunnelIPs[ib.ID] != "10.9.0.2" || b.TunnelIPs[ib.ID] != "10.9.0.3" {
		t.Fatal(a.TunnelIPs, b.TunnelIPs)
	}
	if _, err := clients.UpdateClient(ctx, b.ID, service.ClientInput{Password: a.Password}); err == nil {
		t.Fatal("accepted duplicate password")
	}
	if _, err := clients.UpdateClient(ctx, a.ID, service.ClientInput{InboundIDs: []uint{}}); err != nil {
		t.Fatal(err)
	}
	off := false
	b, err = clients.UpdateClient(ctx, b.ID, service.ClientInput{InboundIDs: ids, Enable: &off})
	if err != nil || b.TunnelIPs[ib.ID] != "10.9.0.3" || b.Password != "second" {
		t.Fatal("lost retained lease or password", err)
	}
	c := add("c", "third")
	if c.TunnelIPs[ib.ID] != "10.9.0.2" {
		t.Fatal("lease not released")
	}
	in.Settings = json.RawMessage(`{"tunAddr":"192.168.1.1/30"}`)
	if _, err := ibs.UpdateInbound(ctx, ib.ID, in); err == nil {
		t.Fatal("shrink orphaned disabled binding")
	}
	rs := service.NewReconcileService(gdb, nil)
	spec, err := rs.BuildDesiredSpec(1, proto.CoreTsubasa)
	if err != nil || len(spec.Inbounds) != 1 || len(spec.Inbounds[0].Users) != 1 || spec.Inbounds[0].Users[0].TunnelIP != "10.9.0.2" {
		t.Fatalf("unexpected active peers %+v: %v", spec, err)
	}
	clone, err := ibs.CloneInbound(ctx, ib.ID, service.CloneInboundInput{TargetNodeID: 2, Port: 17000, CopyClients: true})
	if err != nil {
		t.Fatal(err)
	}
	moved, err := ibs.MoveInbound(ctx, clone.ID, service.MoveInboundInput{TargetNodeID: 3, Port: 18000})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := tsubasa.Parse([]byte(moved.Settings))
	if err != nil || cfg.PortEnd != 18007 {
		t.Fatal(cfg, err)
	}
	in.Settings = json.RawMessage(`{"tunAddr":"192.168.1.1/28"}`)
	if _, err := ibs.UpdateInbound(ctx, ib.ID, in); err != nil {
		t.Fatal(err)
	}
	list, err := clients.ListClients()
	if err != nil || len(list) != 3 || list[1].TunnelIPs[moved.ID] != "10.9.0.3" || list[1].TunnelIPs[ib.ID] != "192.168.1.2" {
		t.Fatal("incorrect address after subnet change", err)
	}
}

func TestTsubasaInboundVersionGate(t *testing.T) {
	gdb := openReleaseTestDB(t)
	for i, version := range []string{"v1.0.0-rc.3", "v301.01", "v310.29"} {
		node := model.Node{ID: uint(i + 1), Name: version, Enabled: true, Cores: []model.NodeCore{{CoreType: proto.CoreTsubasa, Installed: true, InstalledVersion: version, DesiredVersion: "v310.29"}}}
		if err := gdb.Create(&node).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	svc := service.NewInboundService(gdb, nil)
	in := service.InboundInput{NodeID: 1, Port: 15300, CoreType: proto.CoreTsubasa, Protocol: proto.ProtocolTsubasa, Settings: json.RawMessage(`{"clientToClient":true}`)}
	if _, err := svc.CreateInbound(ctx, in); err == nil {
		t.Fatal("legacy accepted client forwarding")
	}
	in.NodeID = 2
	ib, err := svc.CreateInbound(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Settings = json.RawMessage(`{"connWindow":"16M"}`)
	if _, err = svc.UpdateInbound(ctx, ib.ID, in); err == nil {
		t.Fatal("301 accepted 310-only settings")
	}
	if _, err = svc.CloneInbound(ctx, ib.ID, service.CloneInboundInput{TargetNodeID: 1, Port: 15300}); err == nil {
		t.Fatal("incompatible clone accepted")
	}
	if _, err = svc.MoveInbound(ctx, ib.ID, service.MoveInboundInput{TargetNodeID: 1, Port: 15300}); err == nil {
		t.Fatal("incompatible move accepted")
	}
	in.NodeID = 3
	if _, err = svc.CreateInbound(ctx, in); err != nil {
		t.Fatal(err)
	}
}

func TestTsubasaConcurrentAllocation(t *testing.T) {
	gdb := openReleaseTestDB(t)
	ib := model.Inbound{NodeID: 1, Tag: "tsubasa", CoreType: proto.CoreTsubasa, Protocol: proto.ProtocolTsubasa, Port: 15300, Settings: `{"tunAddr":"10.9.0.1/30"}`}
	if err := gdb.Create(&ib).Error; err != nil {
		t.Fatal(err)
	}
	clients := service.NewClientService(gdb, nil)
	results := make(chan error, 2)
	for _, name := range []string{"one", "two"} {
		go func() {
			_, err := clients.CreateClient(t.Context(), service.ClientInput{Email: name, InboundIDs: []uint{ib.ID}})
			results <- err
		}()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("want exactly one binding: %v, %v", first, second)
	}
	list, err := clients.ListClients()
	if err != nil || len(list) != 1 || list[0].TunnelIPs[ib.ID] != "10.9.0.2" {
		t.Fatal("allocation not atomic", err)
	}
}
