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
		{"renamePattern", opts.RenamePattern, maxPatternBytes},
		{"renameReplacement", opts.RenameReplacement, maxReplacementBytes},
		{"prefix", opts.Prefix, maxAffixBytes},
		{"suffix", opts.Suffix, maxAffixBytes},
	} {
		if len(field.value) > field.limit || !utf8.ValidString(field.value) || strings.IndexFunc(field.value, profileControl) >= 0 {
			return fmt.Errorf("%s must be valid UTF-8 without control characters (max %d bytes)", field.name, field.limit)
		}
	}
	if opts.RenamePattern != "" {
		if _, err := regexp.Compile(opts.RenamePattern); err != nil {
			return fmt.Errorf("invalid renamePattern: %w", err)
		}
	} else if opts.RenameReplacement != "" {
		return fmt.Errorf("renameReplacement requires renamePattern")
	}
	if len(opts.Protocols) > 32 || len(opts.Regions) > 256 {
		return fmt.Errorf("too many subscription protocols or regions")
	}
	for _, p := range opts.Protocols {
		switch proto.ProtocolType(strings.ToLower(p)) {
		case proto.ProtocolMieru, proto.ProtocolTsubasa, proto.ProtocolVLESS, proto.ProtocolVMess,
			proto.ProtocolTrojan, proto.ProtocolShadowsocks, proto.ProtocolSOCKS, proto.ProtocolHysteria2,
			proto.ProtocolTUIC, proto.ProtocolAnyTLS, proto.ProtocolNaive:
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
	authorized := make(map[uint]int, len(inbounds))
	for i := range inbounds {
		if _, seen := authorized[inbounds[i].ID]; !seen {
			authorized[inbounds[i].ID] = i
		}
	}
	protocols := make(map[string]bool, len(opts.Protocols))
	for _, p := range opts.Protocols {
		protocols[strings.ToLower(p)] = true
	}
	include, exclude := strings.ToLower(opts.Include), strings.ToLower(opts.Exclude)
	keys := make(map[uint]string)
	var selected []model.Inbound
	for _, group := range groups {
		regionOK := len(opts.Regions) == 0 || slices.Contains(opts.Regions, group.Region)
		for _, id := range group.InboundIDs {
			i, ok := authorized[id]
			if !ok {
				continue
			}
			delete(authorized, id)
			ib := &inbounds[i]
			if !regionOK || (len(protocols) != 0 && !protocols[string(ib.Protocol)]) {
				continue
			}
			if include != "" || exclude != "" {
				node := strings.ToLower(nodes[ib.NodeID].Name)
				remark := strings.ToLower(ib.Remark)
				matches := func(s string) bool { return strings.Contains(node, s) || strings.Contains(remark, s) }
				if (include != "" && !matches(include)) || (exclude != "" && matches(exclude)) {
					continue
				}
			}
			switch opts.Sort {
			case "name":
				keys[id] = strings.ToLower(ib.Remark)
			case "protocol":
				keys[id] = string(ib.Protocol)
			case "region":
				keys[id] = group.Region
			}
			selected = append(selected, *ib)
		}
	}
	if len(keys) != 0 {
		sort.SliceStable(selected, func(i, j int) bool {
			return keys[selected[i].ID] < keys[selected[j].ID]
		})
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
	var re *regexp.Regexp
	if opts.RenamePattern != "" && len(opts.RenamePattern) <= maxPatternBytes && len(opts.RenameReplacement) <= maxReplacementBytes {
		re, _ = regexp.Compile(opts.RenamePattern) // Validated on save; ignore corrupt stored patterns.
	}
	return func(name, region string) string {
		prefix := basePrefix
		if opts.AddFlag && isRegionCode(region) {
			const indicatorA = '\U0001F1E6'
			prefix = string(indicatorA+rune(region[0]-'A')) + string(indicatorA+rune(region[1]-'A')) + " " + prefix
		}
		// Bound both inputs before expanding capture references, not just the final name.
		name = profileText(name, maxProfileNameBytes)
		if re != nil {
			renamed := re.ReplaceAllString(name, opts.RenameReplacement)
			if strings.TrimSpace(renamed) != "" {
				name = renamed
			}
		}
		return prefix + profileText(name, maxProfileNameBytes-len(prefix)-len(suffix)) + suffix
	}
}
