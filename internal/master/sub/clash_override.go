package sub

import (
	"fmt"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const maxClashOverrideBytes = 16 << 10

type clashOverride struct {
	settings map[string]any
	rules    []string
	replace  bool
}

func validateClashOverride(raw string) error {
	_, err := parseClashOverride(raw, nil)
	return err
}

func parseClashOverride(raw string, providers map[string]ruleProvider) (clashOverride, error) {
	if len(raw) > maxClashOverrideBytes || !utf8.ValidString(raw) {
		return clashOverride{}, fmt.Errorf("clashOverride must be UTF-8 (max %d bytes)", maxClashOverrideBytes)
	}
	if strings.TrimSpace(raw) == "" {
		return clashOverride{}, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil || dec.Decode(new(yaml.Node)) != io.EOF ||
		len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode || !simpleClashYAML(doc.Content[0], 0) {
		return clashOverride{}, fmt.Errorf("clashOverride must be one YAML mapping without tags, anchors or aliases")
	}
	var o clashOverride
	// Decode checks duplicate keys at every level. Never emit the original YAML or comments.
	if err := doc.Decode(&o.settings); err != nil {
		return clashOverride{}, fmt.Errorf("invalid clashOverride: %w", err)
	}
	for key, value := range o.settings {
		if key == "rules" || key == "prepend-rules" {
			if len(o.rules) != 0 {
				return clashOverride{}, fmt.Errorf("clashOverride cannot combine rules and prepend-rules")
			}
			o.replace = key == "rules"
			items, _ := value.([]any)
			if len(items) == 0 {
				return clashOverride{}, fmt.Errorf("clashOverride.%s requires a nonempty list", key)
			}
			for i, item := range items {
				rule, _ := item.(string)
				if !validClashRule(rule, o.replace && i == len(items)-1, providers) {
					return clashOverride{}, fmt.Errorf("invalid clashOverride.%s rule %d", key, i+1)
				}
				o.rules = append(o.rules, rule)
			}
			delete(o.settings, key)
		} else if key == "sniffer" {
			if err := validateClashSniffer(value); err != nil {
				return clashOverride{}, err
			}
		} else if key == "dns" {
			dns, _ := value.(map[string]any)
			if len(dns) == 0 {
				return clashOverride{}, fmt.Errorf("clashOverride.dns requires a nonempty mapping")
			}
			for field, setting := range dns {
				if !validClashDNS(field, setting) {
					return clashOverride{}, fmt.Errorf("unsupported or invalid clashOverride.dns.%s", field)
				}
			}
		} else if !validClashSetting(key, value) {
			return clashOverride{}, fmt.Errorf("unsupported or invalid clashOverride field %q", key)
		}
	}
	return o, nil
}

// Check before Decode so aliases can never expand. The deepest supported value
// is sniffer.sniff.TLS.ports[0]. Bound duplicate-key checking as well.
func simpleClashYAML(n *yaml.Node, depth int) bool {
	if depth > 5 || len(n.Content) > 512 || n.Anchor != "" || n.Kind == yaml.AliasNode || n.Style&yaml.TaggedStyle != 0 {
		return false
	}
	for i, child := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && child.ShortTag() != "!!str" {
			return false
		}
		if !simpleClashYAML(child, depth+1) {
			return false
		}
	}
	return true
}

func validClashSetting(key string, v any) bool {
	switch key {
	case "mode":
		return v == "rule" || v == "global" || v == "direct"
	case "log-level":
		return v == "silent" || v == "error" || v == "warning" || v == "info" || v == "debug"
	case "ipv6", "unified-delay", "tcp-concurrent":
		_, ok := v.(bool)
		return ok
	case "mixed-port", "port", "socks-port":
		port, _ := v.(int)
		return port > 0 && port <= 65535
	case "hosts":
		fields, _ := v.(map[string]any)
		for name, value := range fields {
			if !clashHost.MatchString(name) || !(clashIP(value) || clashList(value, clashIP)) {
				return false
			}
		}
		return len(fields) > 0
	}
	return false
}

var clashHost = regexp.MustCompile(`^([+*]\.)?[a-zA-Z0-9_-]+(\.[a-zA-Z0-9_-]+)*$`)

func clashIP(v any) bool {
	s, _ := v.(string)
	ip, err := netip.ParseAddr(s)
	return err == nil && ip.Zone() == ""
}

func clashList(v any, valid func(any) bool) bool {
	items, _ := v.([]any)
	for _, item := range items {
		if !valid(item) {
			return false
		}
	}
	return len(items) > 0
}

func validateClashSniffer(v any) error {
	fields, _ := v.(map[string]any)
	if len(fields) == 0 {
		return fmt.Errorf("clashOverride.sniffer requires a nonempty mapping")
	}
	for name, value := range fields {
		switch name {
		case "enable", "parse-pure-ip", "force-dns-mapping", "override-destination":
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("clashOverride.sniffer.%s must be boolean", name)
			}
		case "sniff":
			protocols, _ := value.(map[string]any)
			if len(protocols) == 0 {
				return fmt.Errorf("clashOverride.sniffer.sniff requires TLS, HTTP or QUIC")
			}
			for protocol, config := range protocols {
				if protocol != "TLS" && protocol != "HTTP" && protocol != "QUIC" {
					return fmt.Errorf("unsupported clashOverride.sniffer.sniff protocol %q", protocol)
				}
				options, _ := config.(map[string]any)
				if len(options) != 1 || !clashList(options["ports"], func(v any) bool {
					port, _ := v.(int)
					return port >= 1 && port <= 65535
				}) {
					return fmt.Errorf("clashOverride.sniffer.sniff.%s accepts only ports: a nonempty list of integers 1-65535", protocol)
				}
			}
		default:
			return fmt.Errorf("unsupported clashOverride.sniffer field %q", name)
		}
	}
	return nil
}

var dnsLabel = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func clashFilterDomain(v any) bool {
	host, _ := v.(string)
	if strings.HasPrefix(host, "*.") || strings.HasPrefix(host, "+.") {
		host = host[2:]
	}
	if len(host) == 0 || len(host) > 253 || clashIP(host) {
		return false
	}
	for label := range strings.SplitSeq(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func validClashDNS(key string, v any) bool {
	switch key {
	case "enable", "ipv6", "use-hosts", "respect-rules", "prefer-h3":
		_, ok := v.(bool)
		return ok
	case "enhanced-mode":
		return v == "fake-ip" || v == "redir-host"
	case "fake-ip-filter":
		items, _ := v.([]any)
		return len(items) <= 256 && clashList(v, clashFilterDomain)
	case "fake-ip-range":
		s, _ := v.(string)
		prefix, err := netip.ParsePrefix(s)
		return err == nil && prefix.Addr().Is4() && prefix.Bits() >= 16 && prefix.Bits() <= 30
	case "default-nameserver":
		return clashList(v, clashIP)
	case "nameserver", "fallback", "proxy-server-nameserver", "direct-nameserver":
		return clashList(v, clashResolver)
	}
	return false
}

func clashResolver(v any) bool {
	if clashIP(v) {
		return true
	}
	s, _ := v.(string)
	u, err := url.Parse(s)
	if err != nil || u.User != nil || strings.ContainsAny(s, "?#%*+ ") || strings.HasSuffix(u.Host, ":") ||
		(u.Port() != "" && !clashPort(u.Port())) || !(clashIP(u.Hostname()) || clashHost.MatchString(u.Hostname())) {
		return false
	}
	return u.Scheme == "https" || ((u.Scheme == "tls" || u.Scheme == "tcp") && u.Path == "")
}

func clashPort(s string) bool {
	port, err := strconv.ParseUint(s, 10, 16)
	return err == nil && port != 0
}

// Rule sets must refer to a provider declared in the structured routing config.
func validClashRule(s string, allowMatch bool, providers map[string]ruleProvider) bool {
	parts := strings.Split(s, ",")
	if len(parts) == 2 {
		return allowMatch && parts[0] == "MATCH" && templateGroup.MatchString(parts[1])
	}
	if len(parts) < 3 || len(parts) > 4 || !templateGroup.MatchString(parts[2]) {
		return false
	}
	if len(parts) == 4 && parts[3] != "no-resolve" {
		return false
	}
	switch parts[0] {
	case "RULE-SET":
		_, ok := providers[parts[1]]
		return ok
	case "GEOIP", "GEOSITE":
		return geoName.MatchString(parts[1]) && (parts[0] == "GEOIP" || len(parts) == 3)
	}
	if parts[0] == "IP-CIDR" || parts[0] == "IP-CIDR6" {
		p, err := netip.ParsePrefix(parts[1])
		return err == nil && p.Addr().Is6() == (parts[0] == "IP-CIDR6")
	}
	if len(parts) != 3 {
		return false
	}
	switch parts[0] {
	case "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD":
		return clashHost.MatchString(parts[1])
	case "SRC-PORT", "DST-PORT":
		return clashPort(parts[1])
	case "NETWORK":
		return parts[1] == "TCP" || parts[1] == "UDP"
	}
	return false
}

func (o clashOverride) writeHeader(b *strings.Builder, port int) {
	if len(o.settings) != 0 {
		header := map[string]any{"mixed-port": port, "allow-lan": false, "mode": "rule", "log-level": "info"}
		maps.Copy(header, o.settings)
		if data, err := yaml.Marshal(header); err == nil {
			b.Write(data)
			return
		}
	}
	fmt.Fprintf(b, "mixed-port: %d\nallow-lan: false\nmode: rule\nlog-level: info\n", port)
}
