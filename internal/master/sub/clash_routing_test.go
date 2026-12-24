package sub

import (
	"slices"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"go.yaml.in/yaml/v3"
)

type routingDocument struct {
	Providers map[string]ruleProvider `yaml:"rule-providers"`
	Groups    []struct {
		Name    string
		Type    string
		Proxies []string
	} `yaml:"proxy-groups"`
	Rules []string
}

func renderRouting(t *testing.T, b *SubscriptionBundle) routingDocument {
	t.Helper()
	var cfg routingDocument
	if err := ValidateOptions(model.SubscriptionOptions{ClashRouting: b.ClashRouting, ClashOverride: b.ClashOverride}); err != nil {
		t.Fatal(err)
	}
	out := BuildClashYAML(b, map[string]bool{"tuic": true})
	if err := yaml.Unmarshal([]byte(out), &cfg); err != nil {
		t.Fatal(err)
	}
	if out != BuildClashYAML(b, map[string]bool{"tuic": true}) {
		t.Fatal("unstable render")
	}
	return cfg
}

func TestClashRouting(t *testing.T) {
	tpl := DefaultSubscriptionTemplate("clash")
	tpl.GroupName = "主组"
	r := &model.ClashRouting{Preset: "acl-standard", RegionGroups: true, Interval: 7200, Disabled: []string{"Apple"},
		Groups:    []model.ClashGroup{{Name: "Japan", Type: "url-test", Region: "JP", Filter: "^HK"}, {Name: "Studio", Type: "select", Filter: "^absent"}},
		Providers: []model.ClashProvider{{Name: "MySet", URL: "https://example.com/test.mrs", Format: "mrs", Behavior: "domain", Target: "Japan", Interval: 3600}}}
	b := &SubscriptionBundle{Template: &tpl, ClashRouting: r, ClashOverride: "prepend-rules: ['GEOSITE,cn,DIRECT', 'GEOIP,US,Proxy,no-resolve']", LinkItems: []ShareLinkItem{
		{InboundRemark: "HK1", Region: "JP", ClashConfig: "- name: HK1"},
		{InboundRemark: "🇭🇰 node", ClashConfig: "- name: '🇭🇰 node'"},
		{InboundRemark: "Japan", ClashConfig: "- name: Japan"},
		{InboundRemark: "YouTube", ClashConfig: "- name: YouTube"},
		{InboundRemark: "US1", Protocol: "tuic", ClashConfig: "- name: US1"},
	}}
	cfg := renderRouting(t, b)
	if len(cfg.Providers) != 10 || cfg.Providers["ACL-Apple"].URL != "" || cfg.Providers["ACL-OpenAi"].URL != aclBase+"Ruleset/OpenAi.yaml" || cfg.Providers["ACL-BanAD"].Interval != 7200 || cfg.Providers["MySet"].Interval != 3600 {
		t.Fatalf("wrong providers: %+v", cfg.Providers)
	}
	if !slices.Equal(cfg.Rules[:3], []string{"GEOSITE,cn,DIRECT", "GEOIP,US,主组,no-resolve", "RULE-SET,MySet,Japan-2"}) || !slices.Contains(cfg.Rules, "RULE-SET,ACL-YouTube,YouTube-2") || !slices.Equal(cfg.Rules[len(cfg.Rules)-3:], []string{"RULE-SET,ACL-ChinaDomain,DIRECT", "GEOIP,CN,DIRECT", "MATCH,主组"}) {
		t.Fatal(cfg.Rules)
	}
	groups := map[string][]string{}
	for _, g := range cfg.Groups {
		if groups[g.Name] != nil || len(g.Proxies) == 0 {
			t.Fatal(g)
		}
		groups[g.Name] = g.Proxies
	}
	for name, want := range map[string]string{"Japan-2": "HK1", "Studio": "REJECT", "Region JP": "HK1", "Region HK": "🇭🇰 node", "YouTube-2": "主组"} {
		if len(groups[name]) == 0 || groups[name][0] != want {
			t.Fatalf("%s: %v", name, groups)
		}
	}
	if groups["Region US"] != nil || !slices.Contains(groups["主组"], "Region JP") {
		t.Fatal(groups)
	}
	b.ClashOverride = "rules: ['RULE-SET,MySet,Studio', 'MATCH,Proxy']"
	cfg = renderRouting(t, b)
	if len(cfg.Providers) != 1 || !strings.HasPrefix(cfg.Providers["MySet"].Path, "./ruleset/mcui-") || !slices.Equal(cfg.Rules, []string{"RULE-SET,MySet,Studio", "MATCH,主组"}) {
		t.Fatal(cfg)
	}
}

func TestClashRoutingPresets(t *testing.T) {
	b := &SubscriptionBundle{}
	legacy := BuildClashYAML(b, nil)
	r := &model.ClashRouting{}
	b.ClashRouting = r
	if BuildClashYAML(b, nil) != legacy {
		t.Fatal("empty routing changed output")
	}
	for _, test := range []struct {
		preset, rule string
		count        int
	}{
		{"bypass", "GEOSITE,cn,DIRECT", 0}, {"acl-lite", "RULE-SET,ACL-ProxyLite,Proxy", 2}, {"acl-standard", "RULE-SET,ACL-BanAD,REJECT", 10},
	} {
		r.Preset = test.preset
		c := renderRouting(t, b)
		if !slices.Contains(c.Rules, test.rule) || len(c.Providers) != test.count || c.Rules[len(c.Rules)-1] != "MATCH,Proxy" {
			t.Fatal(c)
		}
		for _, p := range c.Providers {
			if p.Interval != 86400 || p.Format != "yaml" || p.Behavior != "classical" || p.Type != "http" {
				t.Fatal(p)
			}
		}
	}
	r.Disabled = []string{"BanAD"}
	if cfg := renderRouting(t, b); len(cfg.Providers) != 8 {
		t.Fatal(cfg)
	}
	b.ClashOverride = "rules: ['MATCH,DIRECT']"
	if c := renderRouting(t, b); len(c.Providers) != 0 || len(c.Rules) != 1 {
		t.Fatal(c)
	}
}

func TestInvalidRoutingRejectedOnWriteAndRender(t *testing.T) {
	want := BuildClashYAML(&SubscriptionBundle{}, nil)
	check := func(r model.ClashRouting) {
		t.Helper()
		if ValidateOptions(model.SubscriptionOptions{ClashRouting: &r}) == nil || BuildClashYAML(&SubscriptionBundle{ClashRouting: &r, ClashOverride: "port: 9000"}, nil) != want {
			t.Fatalf("accepted invalid config %+v", r)
		}
	}
	check(model.ClashRouting{Preset: "unknown"})
	check(model.ClashRouting{Interval: -1})
	check(model.ClashRouting{Groups: []model.ClashGroup{{Type: "select", Name: "Auto"}}})
	check(model.ClashRouting{Groups: []model.ClashGroup{{Type: "select", Name: "Test", Filter: "["}}})
	p := model.ClashProvider{Name: "Ads", URL: "https://rules.example.org/rules.yaml", Target: "REJECT", Behavior: "classical", Format: "yaml"}
	check(model.ClashRouting{Providers: []model.ClashProvider{p, p}})
	for _, raw := range []string{"http://example.org", "https://localhost.local", "https://a.example.org/#token", "https://user@example.org", "https://127.0.0.1", "https://example.org/x\nproxies: []"} {
		v := p
		v.URL = raw
		check(model.ClashRouting{Providers: []model.ClashProvider{v}})
	}
	for _, field := range []string{"Name", "Format", "Target"} {
		v := p
		switch field {
		case "Name":
			v.Name = "../x"
		case "Format":
			v.Format = "mrs"
		case "Target":
			v.Target = "missing"
		}
		check(model.ClashRouting{Providers: []model.ClashProvider{v}})
	}
}
