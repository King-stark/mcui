package sub

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"go.yaml.in/yaml/v3"
)

const aclBase = "https://raw.githubusercontent.com/ACL4SSR/ACL4SSR/master/Clash/Providers/"

var (
	aclServices = []string{"OpenAi", "YouTube", "Netflix", "Telegram", "Microsoft", "Apple"}
	ruleSetName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
	geoName     = regexp.MustCompile(`^!?[a-zA-Z0-9_@.-]{1,100}$`)
)

type ruleProvider struct {
	Type     string `yaml:"type"`
	URL      string `yaml:"url"`
	Behavior string `yaml:"behavior"`
	Format   string `yaml:"format"`
	Path     string `yaml:"path"`
	Interval int    `yaml:"interval"`
}

type clashGroup struct {
	model.ClashGroup
	filter *regexp.Regexp
}

type clashPlan struct {
	override  clashOverride
	regions   bool
	groups    []clashGroup
	services  []string
	providers map[string]ruleProvider
	rules     []string
}

func validInterval(n int) bool { return n == 0 || n >= 3600 && n <= 604800 }

func validRuleURL(raw string) bool {
	m := templateURL.FindStringSubmatch(raw)
	if len(raw) > 512 || m == nil || len(m[1]) > 253 || strings.Contains(raw, "/../") {
		return false
	}
	return !slices.Contains([]string{"local", "localhost", "internal", "lan", "home", "arpa", "onion"}, strings.ToLower(m[2]))
}

// Compile once per render, using the same validation as preview/save. Paths,
// provider type and the group graph are never taken from arbitrary YAML.
func compileClash(r *model.ClashRouting, raw string) (clashPlan, error) {
	var plan clashPlan
	if r != nil {
		if err := plan.configure(*r); err != nil {
			return clashPlan{}, err
		}
	}
	o, err := parseClashOverride(raw, plan.providers)
	if err != nil {
		return clashPlan{}, err
	}
	plan.override = o
	if o.replace {
		// Don't download a single unused list when the user replaces all rules.
		used := make(map[string]ruleProvider)
		for _, rule := range o.rules {
			if strings.HasPrefix(rule, "RULE-SET,") {
				name := strings.Split(rule, ",")[1]
				used[name] = plan.providers[name]
			}
		}
		plan.providers, plan.rules = used, nil
	}
	return plan, nil
}

func (p *clashPlan) configure(r model.ClashRouting) error {
	if !slices.Contains([]string{"", "bypass", "acl-lite", "acl-standard"}, r.Preset) || !validInterval(r.Interval) {
		return fmt.Errorf("invalid clashRouting preset or interval (3600–604800 seconds)")
	}
	if len(r.Providers) > 16 || len(r.Groups) > 16 || len(r.Disabled) > len(aclServices)+1 {
		return fmt.Errorf("clashRouting supports at most 16 providers and 16 groups")
	}
	for _, key := range r.Disabled {
		if key != "BanAD" && !slices.Contains(aclServices, key) {
			return fmt.Errorf("unknown clashRouting service %q", key)
		}
	}
	if r.Interval == 0 {
		r.Interval = 86400
	}
	p.regions = r.RegionGroups
	targets := map[string]bool{"Proxy": true, "DIRECT": true, "REJECT": true, "Auto": true}
	if r.Preset == "acl-standard" {
		for _, name := range aclServices {
			if !slices.Contains(r.Disabled, name) {
				p.services = append(p.services, name)
				targets[name] = true
			}
		}
	}
	for i, g := range r.Groups {
		if !templateGroup.MatchString(g.Name) || strings.TrimSpace(g.Name) != g.Name || targets[g.Name] ||
			slices.Contains([]string{"GLOBAL", "PASS", "REJECT-DROP", "COMPATIBLE"}, g.Name) ||
			(g.Type != "select" && g.Type != "url-test") || (g.Region != "" && !isRegionCode(g.Region)) || len(g.Filter) > 256 {
			return fmt.Errorf("invalid or duplicate clashRouting group %d", i+1)
		}
		re, err := regexp.Compile(g.Filter)
		if err != nil {
			return fmt.Errorf("clashRouting group %d: %w", i+1, err)
		}
		p.groups = append(p.groups, clashGroup{g, re})
		targets[g.Name] = true
	}
	p.providers = make(map[string]ruleProvider)
	add := func(name, url, behavior, format, target string, interval int) {
		if interval == 0 {
			interval = r.Interval
		}
		key := sha256.Sum256([]byte(url + "\n" + behavior + "\n" + format))
		path := fmt.Sprintf("./ruleset/mcui-%x.%s", key[:12], format)
		p.providers[name] = ruleProvider{"http", url, behavior, format, path, interval}
		p.rules = append(p.rules, "RULE-SET,"+name+","+target)
	}
	for i, v := range r.Providers {
		if !ruleSetName.MatchString(v.Name) || strings.HasPrefix(v.Name, "ACL-") || p.providers[v.Name].URL != "" || !targets[v.Target] ||
			!slices.Contains([]string{"domain", "ipcidr", "classical"}, v.Behavior) || !slices.Contains([]string{"yaml", "text", "mrs"}, v.Format) ||
			(v.Behavior == "classical" && v.Format == "mrs") || !validInterval(v.Interval) || !validRuleURL(v.URL) {
			return fmt.Errorf("invalid clashRouting provider %d: check unique name, HTTPS domain/path, behavior, format, target and interval", i+1)
		}
		add(v.Name, v.URL, v.Behavior, v.Format, v.Target, v.Interval)
	}
	if r.Preset == "" {
		return nil
	}
	p.rules = append(p.rules, "DOMAIN-SUFFIX,local,DIRECT", "DOMAIN,localhost,DIRECT", "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve", "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve", "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve", "IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
		"IP-CIDR6,::1/128,DIRECT,no-resolve", "IP-CIDR6,fc00::/7,DIRECT,no-resolve", "IP-CIDR6,fe80::/10,DIRECT,no-resolve")
	acl := func(file, target string) {
		add("ACL-"+strings.TrimPrefix(file, "Ruleset/"), aclBase+file+".yaml", "classical", "yaml", target, 0)
	}
	switch r.Preset {
	case "bypass":
		p.rules = append(p.rules, "GEOSITE,cn,DIRECT")
	case "acl-lite", "acl-standard":
		if r.Preset == "acl-standard" {
			if !slices.Contains(r.Disabled, "BanAD") {
				acl("UnBan", "DIRECT")
				acl("BanAD", "REJECT")
			}
			for _, name := range p.services {
				acl("Ruleset/"+name, name)
			}
			acl("ProxyGFWlist", "Proxy")
		} else {
			acl("ProxyLite", "Proxy")
		}
		acl("ChinaDomain", "DIRECT")
	}
	p.rules = append(p.rules, "GEOIP,CN,DIRECT")
	return nil
}

func (p clashPlan) writeRules(b *strings.Builder, targets map[string]string) {
	if len(p.providers) > 0 {
		data, _ := yaml.Marshal(map[string]any{"rule-providers": p.providers})
		b.Write(data)
	}
	b.WriteString("rules:\n")
	for _, list := range [][]string{p.override.rules, p.rules} {
		for _, rule := range list {
			parts := strings.Split(rule, ",")
			i := min(2, len(parts)-1)
			if name, ok := targets[parts[i]]; ok {
				parts[i] = name
			}
			b.WriteString("  - " + yamlQuoted(strings.Join(parts, ",")) + "\n")
		}
	}
	if !p.override.replace {
		b.WriteString("  - MATCH," + targets["Proxy"] + "\n")
	}
}
