package sub

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
)

// Use the first group's explicit region before considering the final display name.
var commonRegions = []struct {
	code    string
	pattern *regexp.Regexp
}{
	{"HK", regexp.MustCompile(`(?i)香港|🇭🇰|hong[ -]?kong|\bHK\d*\b`)},
	{"TW", regexp.MustCompile(`(?i)台[湾灣北]|臺[灣北]|🇹🇼|taiwan|taipei|\bTW\d*\b`)},
	{"JP", regexp.MustCompile(`(?i)日本|东京|東京|大阪|🇯🇵|japan|tokyo|osaka|\bJP\d*\b`)},
	{"SG", regexp.MustCompile(`(?i)新加坡|狮城|🇸🇬|singapore|\bSG\d*\b`)},
	{"US", regexp.MustCompile(`(?i)美国|美國|洛杉矶|🇺🇸|united states|\bUSA?\d*\b`)},
	{"KR", regexp.MustCompile(`(?i)韩国|韓國|首尔|🇰🇷|korea|seoul|\bKR\d*\b`)},
}

type routingNode struct {
	name, region string
}

func (n routingNode) regionCode() string {
	if isRegionCode(n.region) {
		return n.region
	}
	for _, region := range commonRegions {
		if region.pattern.MatchString(n.name) {
			return region.code
		}
	}
	return ""
}

// All members are serialized YAML scalars from the filtered proxy list or
// locally allocated groups. Leaves never reference parents or other leaves.
func (p clashPlan) writeGroups(b *strings.Builder, tpl model.SubscriptionTemplate, names []string, nodes []routingNode) map[string]string {
	targets := map[string]string{"Proxy": tpl.GroupName}
	if len(names) == 0 {
		targets["Auto"] = "REJECT"
	}
	used := map[string]bool{yamlString(tpl.GroupName): true, "Auto": true, "DIRECT": true, "REJECT": true}
	for _, name := range names {
		used[name] = true
	}
	allocate := func(base string) string {
		name := base
		for i := 2; used[yamlString(name)]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		used[yamlString(name)] = true
		return name
	}
	write := func(name, kind string, members []string) {
		if len(members) == 0 {
			kind, members = "select", []string{"REJECT"}
		}
		b.WriteString("  - name: " + yamlString(name) + "\n    type: " + kind + "\n")
		if kind == "url-test" {
			b.WriteString("    url: " + tpl.TestURL + "\n")
			fmt.Fprintf(b, "    interval: %d\n", tpl.IntervalSeconds)
		}
		b.WriteString("    proxies:\n")
		for _, member := range members {
			b.WriteString("      - " + member + "\n")
		}
	}
	type leaf struct {
		name, kind string
		members    []string
	}
	var leaves []leaf
	var choices []string
	if len(names) > 0 {
		choices = append(choices, "Auto")
	}
	if p.regions || len(p.groups) > 0 {
		byRegion := make(map[string][]string)
		for i, n := range nodes {
			nodes[i].region = n.regionCode()
			if p.regions && nodes[i].region != "" {
				byRegion[nodes[i].region] = append(byRegion[nodes[i].region], names[i])
			}
		}
		for _, g := range p.groups {
			name := allocate(g.Name)
			targets[g.Name] = name
			var members []string
			for i, n := range nodes {
				if (g.Region == "" || n.region == g.Region) && g.filter.MatchString(n.name) {
					members = append(members, names[i])
				}
			}
			leaves = append(leaves, leaf{name, g.Type, members})
			choices = append(choices, yamlString(name))
		}
		for _, code := range slices.Sorted(maps.Keys(byRegion)) {
			name := allocate("Region " + code)
			leaves = append(leaves, leaf{name, "url-test", byRegion[code]})
			choices = append(choices, yamlString(name))
		}
	}
	b.WriteString("proxy-groups:\n")
	write(tpl.GroupName, "select", slices.Concat(choices, names, []string{"DIRECT"}))
	if len(names) > 0 {
		write("Auto", "url-test", names)
	}
	for _, g := range leaves {
		write(g.name, g.kind, g.members)
	}
	for _, service := range p.services {
		name := allocate(service)
		targets[service] = name
		write(name, "select", slices.Concat([]string{yamlString(tpl.GroupName)}, choices, []string{"DIRECT", "REJECT"}))
	}
	return targets
}
