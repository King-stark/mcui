package sub

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestClashOverrideRendering(t *testing.T) {
	tpl := DefaultSubscriptionTemplate("clash")
	tpl.MixedPort, tpl.GroupName, tpl.IntervalSeconds = 8888, "我的代理", 90
	bundle := &SubscriptionBundle{Template: &tpl, LinkItems: []ShareLinkItem{
		{Protocol: "vless", ClashConfig: "- name: 'my node'\n  type: vless"},
		{Protocol: "tuic", ClashConfig: "- name: skipped\n  type: tuic"},
	}}
	render := func(raw string) string {
		t.Helper()
		if err := validateClashOverride(raw); err != nil {
			t.Fatal(err)
		}
		bundle.ClashOverride = raw
		return BuildClashYAML(bundle, map[string]bool{"tuic": true})
	}
	base := render("")
	if !strings.HasPrefix(base, "mixed-port: 8888\nallow-lan: false\nmode: rule\nlog-level: info\nproxies:\n") || render("  \n") != base || render("{}") != base {
		t.Fatalf("changed default output:\n%s", base)
	}
	got := render(`
mode: global
log-level: warning
ipv6: true
mixed-port: 9000
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver: [1.1.1.1, https://dns.example.org/dns-query]
hosts:
  local.test: 127.0.0.1
  '+.example.org': [192.0.2.1, '2001:db8::1']
prepend-rules:
  - DOMAIN-SUFFIX,example.org,DIRECT
  - IP-CIDR,10.0.0.0/8,我的代理,no-resolve
`)
	var cfg struct {
		Mode  string
		Log   string `yaml:"log-level"`
		IPv6  bool
		Port  int `yaml:"mixed-port"`
		DNS   struct{ Nameserver []string }
		Hosts map[string]any
		Rules []string
	}
	if err := yaml.Unmarshal([]byte(got), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Mode != "global" || cfg.Log != "warning" || !cfg.IPv6 || cfg.Port != 9000 ||
		!slices.Equal(cfg.DNS.Nameserver, []string{"1.1.1.1", "https://dns.example.org/dns-query"}) || cfg.Hosts["local.test"] != "127.0.0.1" ||
		!slices.Equal(cfg.Rules, []string{"DOMAIN-SUFFIX,example.org,DIRECT", "IP-CIDR,10.0.0.0/8,我的代理,no-resolve", "MATCH,我的代理"}) {
		t.Fatalf("unexpected settings or rule order:\n%s", got)
	}
	_, generated, _ := strings.Cut(base, "\nproxies:\n")
	generated, _, _ = strings.Cut(generated, "\nrules:\n")
	if !strings.Contains(got, "\nproxies:\n"+generated+"\nrules:\n") || strings.Contains(got, "skipped") || strings.Contains(got, "prepend-rules") {
		t.Fatalf("changed generated proxies or groups:\n%s", got)
	}
	got = render(`rules: ['NETWORK,UDP,REJECT', 'MATCH,DIRECT']`)
	if !strings.HasPrefix(got, "mixed-port: 8888\n") || strings.Contains(got, "MATCH,我的代理") || !strings.Contains(got, "MATCH,DIRECT") {
		t.Fatalf("unexpected rule replacement:\n%s", got)
	}
}

func TestClashSnifferAndFilter(t *testing.T) {
	raw := `sniffer:
  enable: true
  parse-pure-ip: true
  force-dns-mapping: false
  override-destination: false
  sniff:
    TLS: {ports: [443, 8443]}
    HTTP: {ports: [1, 80, 65535]}
    QUIC: {ports: [443]}
dns:
  enhanced-mode: fake-ip
  fake-ip-filter: ['*.lan', '+.local', time.example.org]`
	if err := validateClashOverride(raw); err != nil {
		t.Fatal(err)
	}
	rendered := BuildClashYAML(&SubscriptionBundle{ClashOverride: raw}, nil)
	var want, got map[string]any
	if err := yaml.Unmarshal([]byte(raw), &want); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(rendered), &got); err != nil {
		t.Fatal(err)
	}
	for key, value := range want {
		if !reflect.DeepEqual(value, got[key]) {
			t.Errorf("%s: got %v, want %v", key, got[key], value)
		}
	}
	if err := validateClashOverride("dns: {fake-ip-filter: [" + strings.Repeat("a.lan,", 256) + "]}"); err != nil {
		t.Fatal(err)
	}
}

func TestClashOverrideRejectsAndIgnoresInvalidInput(t *testing.T) {
	bundle := &SubscriptionBundle{}
	base := BuildClashYAML(bundle, nil)
	for _, raw := range []string{
		"[", "[]", "null", "\xff", strings.Repeat(" ", maxClashOverrideBytes+1),
		"mode: rule\n---\nmode: global", "mode: rule\nmode: global", "dns: {enable: true, enable: false}",
		"ipv6: &x true\ntcp-concurrent: *x", "mode: &x global", "mode: !unsafe rule", "<<: {mode: global}",
		"mode: script", "log-level: true", "ipv6: 'true'", "mixed-port: 0", "port: 65536", "socks-port: '8080'",
		"proxies: []", "proxy-groups: []", "rule-providers: {}", "proxy-providers: {}", "script: {}", "allow-lan: true",
		"mode: global\nexternal-controller: 0.0.0.0:9090", "external-ui: /tmp/ui", "listeners: []", "tun: {enable: true}",
		"dns: {listen: ':53'}", "dns: {nameserver: [file:///tmp/dns]}", "dns: {enable: 1}", "dns: {nameserver: 1.1.1.1}",
		"sniffer: {}", "sniffer: {enable: 'true'}", "sniffer: {sniff: {}}", "sniffer: {skip-domain: [test]}",
		"sniffer: {sniff: {SSH: {ports: [22]}}}", "sniffer: {sniff: {HTTP: {ports: [], extra: true}}}",
		"sniffer: {sniff: {TLS: {ports: [443], extra: true}}}", "sniffer: {sniff: {TLS: {ports: [443], ports: [80]}}}",
		"sniffer: {sniff: {TLS: {ports: [0]}}}", "sniffer: {sniff: {QUIC: {ports: [65536]}}}",
		"sniffer: {sniff: {HTTP: {ports: ['80']}}}", "sniffer: {sniff: {HTTP: {ports: []}}}",
		"dns: {fake-ip-filter: [true]}", "dns: {fake-ip-filter: []}", "dns: {fake-ip-filter: ['geosite:cn']}",
		"dns: {fake-ip-filter: ['*.bad..org']}", "dns: {fake-ip-filter: ['+.*.bad']}", "dns: {fake-ip-filter: [127.0.0.1]}",
		"dns: {fake-ip-filter: [" + strings.Repeat("a", 64) + ".net]}", "dns: {fake-ip-filter: [" + strings.Repeat("a.lan,", 257) + "]}",
		"hosts: {example.org: {path: bad}}", "hosts: {local: [127.0.0.1, invalid]}",
		"rules: []", "rules: MATCH,DIRECT", "rules: [1]", `rules: ['MATCH,DIRECT', 'MATCH,REJECT']`,
		`prepend-rules: ['MATCH,DIRECT']`, `rules: ['SCRIPT,x,DIRECT']`, `rules: ['RULE-SET,x,REJECT']`,
		`rules: ["MATCH,DIRECT\nproxies: []"]`, "prepend-rules: ['DOMAIN,x,DIRECT']\nrules: ['MATCH,REJECT']",
	} {
		if validateClashOverride(raw) == nil {
			t.Errorf("accepted invalid override: %.80q", raw)
		}
		bundle.ClashOverride = raw
		if got := BuildClashYAML(bundle, nil); got != base {
			t.Errorf("applied invalid override %.80q:\n%s", raw, got)
		}
	}
}
