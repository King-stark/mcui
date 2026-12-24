package sub

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

const (
	maxProfileNameBytes = 512
	maxPatternBytes     = 256
	maxReplacementBytes = 128
	maxAffixBytes       = 64
)

func profileControl(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
}

func isRegionCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

// Place the original single rule first for older profiles and API clients.
func renameRules(opts model.SubscriptionOptions) []model.RenameRule {
	if opts.RenamePattern == "" && opts.RenameReplacement == "" {
		return opts.RenameRules
	}
	return append([]model.RenameRule{{Pattern: opts.RenamePattern, Replacement: opts.RenameReplacement}}, opts.RenameRules...)
}

// ValidateOptions checks declarative profile settings before they are stored.
func ValidateOptions(opts model.SubscriptionOptions) error {
	switch opts.Sort {
	case "", "group", "name", "protocol", "region":
	default:
		return fmt.Errorf("invalid subscription sort")
	}
	for _, field := range []struct {
		name, value string
		limit       int
	}{
		{"include", opts.Include, 256},
		{"exclude", opts.Exclude, 256},
		{"prefix", opts.Prefix, maxAffixBytes},
		{"suffix", opts.Suffix, maxAffixBytes},
	} {
		if len(field.value) > field.limit || !utf8.ValidString(field.value) || strings.IndexFunc(field.value, profileControl) >= 0 {
			return fmt.Errorf("%s must be valid UTF-8 without control characters (max %d bytes)", field.name, field.limit)
		}
	}
	rules := renameRules(opts)
	if len(rules) > 32 {
		return fmt.Errorf("at most 32 rename rules are supported")
	}
	for i, r := range rules {
		if r.Pattern == "" || len(r.Pattern) > maxPatternBytes || len(r.Replacement) > maxReplacementBytes || !utf8.ValidString(r.Pattern+r.Replacement) || strings.IndexFunc(r.Pattern+r.Replacement, profileControl) >= 0 {
			return fmt.Errorf("invalid rename rule %d: require pattern (1–256 bytes), replacement (0–128 bytes), no controls", i+1)
		}
		if _, err := regexp.Compile(r.Pattern); err != nil {
			return fmt.Errorf("rename rule %d: %w", i+1, err)
		}
	}
	if _, err := compileClash(opts.ClashRouting, opts.ClashOverride); err != nil {
		return err
	}
	if len(opts.Protocols) > 32 || len(opts.Regions) > 256 {
		return fmt.Errorf("too many subscription protocols or regions")
	}
	for _, p := range opts.Protocols {
		switch proto.ProtocolType(strings.ToLower(p)) {
		case proto.ProtocolMieru, proto.ProtocolTsubasa, proto.ProtocolVLESS, proto.ProtocolVMess,
			proto.ProtocolTrojan, proto.ProtocolShadowsocks, proto.ProtocolSOCKS, proto.ProtocolHysteria2,
			proto.ProtocolTUIC, proto.ProtocolAnyTLS, proto.ProtocolNaive, "http", "hysteria":
		default:
			return fmt.Errorf("invalid subscription protocol")
		}
	}
	for _, region := range opts.Regions {
		if !isRegionCode(region) {
			return fmt.Errorf("subscription regions must be two uppercase letters")
		}
	}
	return nil
}

// InboundRegions assigns each inbound its first group's region, even when empty.
func InboundRegions(groups []model.SubscriptionGroup) map[uint]string {
	regions := make(map[uint]string)
	for _, group := range groups {
		for _, id := range group.InboundIDs {
			if _, seen := regions[id]; !seen {
				regions[id] = group.Region
			}
		}
	}
	return regions
}

// ProcessInbounds intersects ordered group membership with already authorized
// inbounds. A later group cannot override the first occurrence, even if filtered.
func ProcessInbounds(inbounds []model.Inbound, groups []model.SubscriptionGroup, nodes map[uint]model.Node, opts model.SubscriptionOptions) []model.Inbound {
	var result []model.Inbound
	for _, entry := range selectEntries(inbounds, groups, nodes, nil, opts) {
		result = append(result, *entry.inbound)
	}
	return result
}

// Keep remote credentials separate from local records throughout selection.
type selectedEntry struct {
	inbound *model.Inbound
	remote  *model.RemoteEntry
	source  string
	sortKey string
}

func selectEntries(inbounds []model.Inbound, groups []model.SubscriptionGroup, nodes map[uint]model.Node, remotes []model.SubscriptionRemote, opts model.SubscriptionOptions) []selectedEntry {
	authorized := make(map[uint]*model.Inbound, len(inbounds))
	for i := range inbounds {
		if authorized[inbounds[i].ID] == nil {
			authorized[inbounds[i].ID] = &inbounds[i]
		}
	}
	protocols := make(map[string]bool, len(opts.Protocols))
	for _, p := range opts.Protocols {
		protocols[strings.ToLower(p)] = true
	}
	include, exclude := strings.ToLower(opts.Include), strings.ToLower(opts.Exclude)
	var selected []selectedEntry
	add := func(entry selectedEntry, name, protocol, region string) {
		if len(opts.Regions) > 0 && !slices.Contains(opts.Regions, region) || len(protocols) > 0 && !protocols[protocol] {
			return
		}
		name = strings.ToLower(name)
		source := strings.ToLower(entry.source)
		matches := func(s string) bool { return strings.Contains(source, s) || strings.Contains(name, s) }
		if include != "" && !matches(include) || exclude != "" && matches(exclude) {
			return
		}
		switch opts.Sort {
		case "name":
			entry.sortKey = name
		case "protocol":
			entry.sortKey = protocol
		case "region":
			entry.sortKey = region
		}
		selected = append(selected, entry)
	}
	for _, group := range groups {
		for _, id := range group.InboundIDs {
			if ib := authorized[id]; ib != nil {
				delete(authorized, id)
				add(selectedEntry{inbound: ib, source: nodes[ib.NodeID].Name}, ib.Remark, string(ib.Protocol), group.Region)
			}
		}
	}
	for _, remote := range remotes {
		for i := range remote.Entries {
			e := &remote.Entries[i]
			add(selectedEntry{remote: e, source: remote.Name}, e.Name, e.Protocol, "")
		}
	}
	if opts.Sort != "" && opts.Sort != "group" {
		sort.SliceStable(selected, func(i, j int) bool { return selected[i].sortKey < selected[j].sortKey })
	}
	return selected
}

// profileText strips controls and truncates at a UTF-8 character boundary.
func profileText(s string, limit int) string {
	var b strings.Builder
	for _, r := range s {
		if profileControl(r) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NewProfileNamer compiles the pattern once per subscription, not once per Host address.
func NewProfileNamer(opts model.SubscriptionOptions) func(name, region string) string {
	basePrefix := profileText(opts.Prefix, maxAffixBytes)
	suffix := profileText(opts.Suffix, maxAffixBytes)
	type compiledRule struct {
		re          *regexp.Regexp
		replacement string
	}
	var compiled []compiledRule
	for _, rule := range renameRules(opts) {
		if len(compiled) >= 32 || rule.Pattern == "" || len(rule.Pattern) > maxPatternBytes || len(rule.Replacement) > maxReplacementBytes {
			continue
		}
		if re, err := regexp.Compile(rule.Pattern); err == nil {
			compiled = append(compiled, compiledRule{re, rule.Replacement})
		}
	}
	return func(name, region string) string {
		prefix := basePrefix
		if opts.AddFlag && isRegionCode(region) {
			const indicatorA = '\U0001F1E6'
			prefix = string(indicatorA+rune(region[0]-'A')) + string(indicatorA+rune(region[1]-'A')) + " " + prefix
		}
		// Bound both inputs before expanding capture references, not just the final name.
		name = profileText(name, maxProfileNameBytes)
		for _, rule := range compiled {
			renamed := profileText(rule.re.ReplaceAllString(name, rule.replacement), maxProfileNameBytes)
			if strings.TrimSpace(renamed) != "" {
				name = renamed
			}
		}
		return prefix + profileText(name, maxProfileNameBytes-len(prefix)-len(suffix)) + suffix
	}
}
