package tsubasa

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func testInbound() proto.InboundSpec {
	return proto.InboundSpec{
		Tag: "ib-1", Protocol: proto.ProtocolTsubasa, Port: 15300,
		Users: []proto.InboundUserSpec{
			{Email: "a.user@example.com", TunnelIP: "10.9.0.2", Password: `sec"ret\one`},
			{Email: "bob", TunnelIP: "10.9.0.3", Password: "second-key"},
		},
	}
}

func TestServerArgsAndPeers(t *testing.T) {
	ib := testInbound()
	cfg, err := render(ib)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(cfg.args("peers.toml"), " ")
	for _, want := range []string{"-mode server", "-transport udp", "-listen :15300", "-tun-addr 10.9.0.1/24", "-peers peers.toml", "-gateway=true", "-streams=true", "-fec=true", "-harq=true", "-obfs=true"} {
		if !strings.Contains(args, want) {
			t.Fatalf("%q missing from %q", want, args)
		}
	}
	if strings.Contains(args, "password") || strings.Contains(args, "second-key") || strings.Contains(args, "-max-rate") {
		t.Fatalf("unsafe args: %s", args)
	}
	want := `[peer1]
password = "sec\"ret\\one"
ips = ["10.9.0.2"]

[peer2]
password = "second-key"
ips = ["10.9.0.3"]

`
	if got := string(cfg.peers()); got != want {
		t.Fatalf("peers: %s", got)
	}
	slices.Reverse(ib.Users)
	ib.Settings = []byte(`{}`)
	if other, err := render(ib); err != nil || other.hash != cfg.hash {
		t.Fatalf("unstable config: %v", err)
	}
	ib.Settings = []byte(`{"portEnd":15363,"maxRate":"1.5G","fec":false,"obfs":false,"gateway":false}`)
	ib.Listen = "::"
	ranged, err := render(ib)
	if err != nil {
		t.Fatal(err)
	}
	args = strings.Join(ranged.args("peers.toml"), " ")
	for _, want := range []string{"-listen [::]:15300-15363", "-max-rate 1.5G", "-fec=false", "-harq=false", "-obfs=false", "-gateway=false"} {
		if !strings.Contains(args, want) {
			t.Fatalf("%q missing from %q", want, args)
		}
	}
}

func TestGenerationArgsAndRollback(t *testing.T) {
	ib := testInbound()
	legacy, err := render(ib)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(legacy.args("peers"), " ")
	for _, flag := range []string{"-control", "-conn-window", "-reorder-depth", "-client-to-client", "-reorder-hold"} {
		if strings.Contains(args, flag) {
			t.Fatalf("default args include %s", flag)
		}
	}
	ib.Settings = []byte(`{"tunAddr6":"fd09::1/64","clientToClient":true,"reorderHold":"25ms","reorderDepth":128,"connWindow":"8M","control":true}`)
	cfg, err := render(ib)
	if err != nil {
		t.Fatal(err)
	}
	args = strings.Join(cfg.args("peers"), " ")
	for _, flag := range []string{"-tun-addr 10.9.0.1/24,fd09::1/64", "-control unix:control.sock", "-conn-window 8M", "-reorder-depth 128", "-client-to-client=true", "-reorder-hold 25ms"} {
		if !strings.Contains(args, flag) {
			t.Fatalf("missing %s in %s", flag, args)
		}
	}
	if !strings.Contains(string(cfg.peers()), `ips = ["10.9.0.3", "fd09::3"]`) {
		t.Fatal(string(cfg.peers()))
	}
	for _, raw := range []string{`{"tunAddr6":"fd09::1/64"}`, `{"clientToClient":true}`, `{"control":true}`} {
		ib.Settings = []byte(raw)
		old, err := render(ib)
		if err != nil || legacy.permits(old) {
			t.Errorf("unsafe rollback for %s: %v", raw, err)
		}
	}
}

func TestPeerValidationAndRollback(t *testing.T) {
	old, err := render(testInbound())
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*proto.InboundSpec){
		"wrong protocol":     func(i *proto.InboundSpec) { i.Protocol = proto.ProtocolVLESS },
		"invalid port range": func(i *proto.InboundSpec) { i.Settings = []byte(`{"portEnd":15364}`) },
		"no peers":           func(i *proto.InboundSpec) { i.Users = nil },
		"password reuse":     func(i *proto.InboundSpec) { i.Users[0].Password = i.Users[1].Password },
		"invalid password":   func(i *proto.InboundSpec) { i.Users[0].Password = "x\ny" },
		"ip reuse":           func(i *proto.InboundSpec) { i.Users[0].TunnelIP = i.Users[1].TunnelIP },
		"server ip":          func(i *proto.InboundSpec) { i.Users[0].TunnelIP = "10.9.0.1" },
		"subnet":             func(i *proto.InboundSpec) { i.Users[0].TunnelIP = "10.9.0.0/24" },
		"out of pool":        func(i *proto.InboundSpec) { i.Users[0].TunnelIP = "10.9.0.66" },
	} {
		ib := testInbound()
		edit(&ib)
		if _, err := render(ib); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	for name, edit := range map[string]func(*proto.InboundSpec){
		"address change":  func(i *proto.InboundSpec) { i.Users[0].TunnelIP = "10.9.0.4" },
		"password change": func(i *proto.InboundSpec) { i.Users[0].Password = "changed" },
		"removed user":    func(i *proto.InboundSpec) { i.Users = i.Users[1:] },
		"listen change":   func(i *proto.InboundSpec) { i.Listen = "127.0.0.1" },
		"port change":     func(i *proto.InboundSpec) { i.Port++ },
		"disable gateway": func(i *proto.InboundSpec) { i.Settings = []byte(`{"gateway":false}`) },
	} {
		ib := testInbound()
		edit(&ib)
		if cfg, err := render(ib); err != nil || cfg.permits(old) {
			t.Errorf("unsafe rollback for %s: %v", name, err)
		}
	}
	ib := testInbound()
	for n := 4; n <= 66; n++ {
		ib.Users = append(ib.Users, proto.InboundUserSpec{Password: fmt.Sprintf("key%d", n), TunnelIP: fmt.Sprintf("10.9.0.%d", n)})
		if n == 65 {
			if cfg, err := render(ib); err != nil || !cfg.permits(old) {
				t.Fatalf("expected 64 peers with safe rollback: %v", err)
			}
		}
	}
	if _, err := render(ib); err == nil {
		t.Fatal("accepted 65 peers")
	}
}
