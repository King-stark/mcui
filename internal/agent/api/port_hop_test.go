package api

import (
	"encoding/json"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func TestNormalizeHopPortRange(t *testing.T) {
	for _, test := range []struct {
		input string
		want  string
		valid bool
	}{
		{input: "443", want: "443", valid: true},
		{input: "20000 - 20100", want: "20000-20100", valid: true},
		{input: "0", valid: false},
		{input: "65536", valid: false},
		{input: "20000-19999", valid: false},
		{input: "1000-2000-3000", valid: false},
	} {
		got, err := normalizeHopPortRange(test.input)
		if (err == nil) != test.valid {
			t.Fatalf("normalizeHopPortRange(%q) error = %v, want valid %t", test.input, err, test.valid)
		}
		if err == nil && got != test.want {
			t.Fatalf("normalizeHopPortRange(%q) = %q, want %q", test.input, got, test.want)
		}
	}
}

func TestHopRulesRequireExplicitManagementAndRejectConflictingTargets(t *testing.T) {
	settings := func(value string) json.RawMessage { return json.RawMessage(value) }
	managed := proto.InboundSpec{
		Tag: "hy2", Protocol: proto.ProtocolHysteria2, Port: 443,
		Settings: settings(`{"hopPorts":"20000-20010,22000","manageHopPorts":true}`),
	}
	rules, err := hopRulesForSpec(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{managed}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rules) != 2 || rules[0].port != 443 || rules[1].ports != "22000" {
		t.Fatalf("unexpected managed rules: %+v", rules)
	}

	rules = append(rules, hopRule{ports: "20005", port: 8443})
	if _, err := combineHopRules(map[proto.CoreType][]hopRule{proto.CoreSingbox: rules}); err == nil {
		t.Fatal("expected conflicting Hysteria 2 port mapping to fail")
	}

	unmanaged := proto.InboundSpec{Tag: "hy2", Protocol: proto.ProtocolHysteria2, Port: 443, Settings: settings(`{"hopPorts":"20000-20010"}`)}
	rules, err = hopRulesForSpec(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{unmanaged}})
	if err != nil || len(rules) != 0 {
		t.Fatalf("unmanaged hopPorts rules = %+v, error = %v", rules, err)
	}
}

func TestPortHopFirewallNamesIsolation(t *testing.T) {
	nftDefault, iptDefault := portHopFirewallNames("")
	if nftDefault != defaultPortHopNFTTable || iptDefault != defaultPortHopIPTablesChain {
		t.Fatalf("empty path got (%q, %q), want defaults", nftDefault, iptDefault)
	}

	nftStd, iptStd := portHopFirewallNames("/var/lib/mcui-agent/port-hops.lkg.json")
	if nftStd != defaultPortHopNFTTable || iptStd != defaultPortHopIPTablesChain {
		t.Fatalf("default dataDir got (%q, %q), want defaults", nftStd, iptStd)
	}

	nft2, ipt2 := portHopFirewallNames("/var/lib/mcui-agent-node2/port-hops.lkg.json")
	nft3, ipt3 := portHopFirewallNames("/var/lib/mcui-agent-node3/port-hops.lkg.json")
	if nft2 == nftDefault || ipt2 == iptDefault {
		t.Fatalf("custom instance should not reuse default firewall names: (%q, %q)", nft2, ipt2)
	}
	if nft2 == nft3 || ipt2 == ipt3 {
		t.Fatalf("distinct instances collided: (%q, %q) vs (%q, %q)", nft2, ipt2, nft3, ipt3)
	}
	if len(ipt2) > 28 || len(ipt3) > 28 {
		t.Fatalf("iptables chain name exceeds 28 chars: %q (%d), %q (%d)", ipt2, len(ipt2), ipt3, len(ipt3))
	}
}
