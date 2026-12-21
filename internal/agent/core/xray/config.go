package xray

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

var managedCertificateIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type FullConfig struct {
	Log              map[string]any   `json:"log"`
	API              map[string]any   `json:"api"`
	DNS              any              `json:"dns,omitempty"`
	FakeDNS          any              `json:"fakedns,omitempty"`
	Stats            map[string]any   `json:"stats"`
	Policy           map[string]any   `json:"policy"`
	Inbounds         []map[string]any `json:"inbounds"`
	Outbounds        []map[string]any `json:"outbounds"`
	Routing          map[string]any   `json:"routing"`
	Observatory      any              `json:"observatory,omitempty"`
	BurstObservatory any              `json:"burstObservatory,omitempty"`
	Reverse          any              `json:"reverse,omitempty"`
}

func RenderConfig(spec proto.DesiredCoreSpec, apiPort int) ([]byte, string, error) {
	return RenderConfigWithCertificateDir(spec, apiPort, "")
}

func RenderConfigWithCertificateDir(spec proto.DesiredCoreSpec, apiPort int, managedCertDir string) ([]byte, string, error) {
	inbounds := make([]map[string]any, 0, len(spec.Inbounds)+1)

	inbounds = append(inbounds, map[string]any{
		"tag":      "mcui-api",
		"listen":   "127.0.0.1",
		"port":     apiPort,
		"protocol": "dokodemo-door",
		"settings": map[string]any{
			"address": "127.0.0.1",
		},
	})

	seenInboundTags := make(map[string]struct{}, len(spec.Inbounds))
	for _, ib := range spec.Inbounds {
		tag := strings.TrimSpace(ib.Tag)
		if tag == reservedAPITag {
			return nil, "", fmt.Errorf("inbound tag %q is reserved", reservedAPITag)
		}
		if tag != "" {
			if _, dup := seenInboundTags[tag]; dup {
				return nil, "", fmt.Errorf("duplicate inbound tag %q", tag)
			}
			seenInboundTags[tag] = struct{}{}
		}
		if skipInbound(ib) {
			continue
		}
		entry, err := renderInbound(ib, managedCertDir)
		if err != nil {
			return nil, "", fmt.Errorf("inbound %q: %w", ib.Tag, err)
		}
		inbounds = append(inbounds, entry)
	}

	outbounds, err := renderOutbounds(spec.Outbounds)
	if err != nil {
		return nil, "", fmt.Errorf("outbounds: %w", err)
	}
	routing, err := renderRouting(spec.Routing)
	if err != nil {
		return nil, "", fmt.Errorf("routing: %w", err)
	}

	dnsCfg, err := decodeOptionalSection("dns", spec.DNS)
	if err != nil {
		return nil, "", err
	}
	fakeDNSCfg, err := decodeOptionalSection("fakedns", spec.FakeDNS)
	if err != nil {
		return nil, "", err
	}
	obsCfg, err := decodeOptionalSection("observatory", spec.Observatory)
	if err != nil {
		return nil, "", err
	}
	burstObsCfg, err := decodeOptionalSection("burstObservatory", spec.BurstObservatory)
	if err != nil {
		return nil, "", err
	}
	revCfg, err := decodeOptionalSection("reverse", spec.Reverse)
	if err != nil {
		return nil, "", err
	}

	cfg := FullConfig{
		Log: map[string]any{
			"loglevel": "warning",
		},
		API: map[string]any{
			"tag":      "mcui-api",
			"services": []string{"HandlerService", "StatsService"},
		},
		Stats: map[string]any{},
		Policy: map[string]any{
			"levels": map[string]any{
				"0": map[string]any{
					"statsUserUplink":   true,
					"statsUserDownlink": true,
				},
			},
			"system": map[string]any{
				"statsInboundUplink":    true,
				"statsInboundDownlink":  true,
				"statsOutboundUplink":   true,
				"statsOutboundDownlink": true,
			},
		},
		Inbounds:         inbounds,
		Outbounds:        outbounds,
		Routing:          routing,
		DNS:              dnsCfg,
		FakeDNS:          fakeDNSCfg,
		Observatory:      obsCfg,
		BurstObservatory: burstObsCfg,
		Reverse:          revCfg,
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:16]), nil
}

func skipInbound(ib proto.InboundSpec) bool {
	if ib.Protocol == proto.ProtocolSOCKS {
		return len(ib.Users) == 0
	}
	// Xray falls back to single-user SS2022 when no clients are present.
	if ib.Protocol != proto.ProtocolShadowsocks || len(ib.Users) != 0 {
		return false
	}
	var settings map[string]any
	if json.Unmarshal(ib.Settings, &settings) != nil {
		return false
	}
	method, _ := settings["method"].(string)
	return strings.HasPrefix(method, "2022-blake3-")
}

func decodeOptionalSection(name string, raw json.RawMessage) (any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var out any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("invalid %s JSON: %w", name, err)
	}
	return out, nil
}

const reservedAPITag = "mcui-api"

func renderOutbounds(raw json.RawMessage) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return []map[string]any{
			{
				"tag":      "direct",
				"protocol": "freedom",
				"settings": map[string]any{},
			},
			{
				"tag":      "blocked",
				"protocol": "blackhole",
				"settings": map[string]any{},
			},
		}, nil
	}
	var outbounds []map[string]any
	if err := json.Unmarshal([]byte(trimmed), &outbounds); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if len(outbounds) == 0 {
		return nil, fmt.Errorf("at least one outbound is required")
	}
	seen := make(map[string]struct{}, len(outbounds))
	for i, ob := range outbounds {
		if ob == nil {
			return nil, fmt.Errorf("outbound[%d] must be an object", i)
		}
		tag, _ := ob["tag"].(string)
		tag = strings.TrimSpace(tag)
		if tag == "" {
			return nil, fmt.Errorf("outbound[%d] missing tag", i)
		}
		if tag == reservedAPITag {
			return nil, fmt.Errorf("outbound tag %q is reserved", reservedAPITag)
		}
		if _, dup := seen[tag]; dup {
			return nil, fmt.Errorf("duplicate outbound tag %q", tag)
		}
		seen[tag] = struct{}{}
		protoName, _ := ob["protocol"].(string)
		if strings.TrimSpace(protoName) == "" {
			return nil, fmt.Errorf("outbound %q missing protocol", tag)
		}
	}
	return outbounds, nil
}

func renderRouting(raw json.RawMessage) (map[string]any, error) {
	apiRule := map[string]any{
		"type":        "field",
		"inboundTag":  []string{reservedAPITag},
		"outboundTag": reservedAPITag,
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]any{
			"domainStrategy": "AsIs",
			"rules": []map[string]any{
				apiRule,
				{
					"type":        "field",
					"ip":          []string{"geoip:private"},
					"outboundTag": "blocked",
				},
			},
		}, nil
	}

	var routing map[string]any
	if err := json.Unmarshal([]byte(trimmed), &routing); err != nil || routing == nil {
		return nil, fmt.Errorf("invalid routing JSON")
	}
	if ds, _ := routing["domainStrategy"].(string); strings.TrimSpace(ds) == "" {
		routing["domainStrategy"] = "AsIs"
	}

	var userRules []any
	if rawRules, exists := routing["rules"]; exists && rawRules != nil {
		list, ok := rawRules.([]any)
		if !ok {
			return nil, fmt.Errorf("routing.rules must be an array")
		}
		userRules = make([]any, 0, len(list))
		for i, item := range list {
			rule, ok := item.(map[string]any)
			if !ok || rule == nil {
				return nil, fmt.Errorf("routing.rules[%d] must be an object", i)
			}
			if outTag, _ := rule["outboundTag"].(string); strings.TrimSpace(outTag) == reservedAPITag {
				return nil, fmt.Errorf("routing.rules[%d] cannot target %q", i, reservedAPITag)
			}
			if balTag, _ := rule["balancerTag"].(string); strings.TrimSpace(balTag) == reservedAPITag {
				return nil, fmt.Errorf("routing.rules[%d] cannot target %q", i, reservedAPITag)
			}
			if inTags, ok := rule["inboundTag"].([]any); ok {
				for _, t := range inTags {
					if s, _ := t.(string); strings.TrimSpace(s) == reservedAPITag {
						return nil, fmt.Errorf("routing.rules[%d].inboundTag cannot reference %q", i, reservedAPITag)
					}
				}
			}
			// Drop disabled rules and strip panel-only metadata keys before Xray loads config.json.
			if enabled, ok := rule["enabled"].(bool); ok && !enabled {
				continue
			}
			cleaned := make(map[string]any, len(rule))
			for k, v := range rule {
				if k == "enabled" || k == "comment" {
					continue
				}
				cleaned[k] = v
			}
			if srcIP, hasSrcIP := cleaned["sourceIP"]; hasSrcIP {
				if _, hasSrc := cleaned["source"]; !hasSrc {
					cleaned["source"] = srcIP
				}
				delete(cleaned, "sourceIP")
			}
			userRules = append(userRules, cleaned)
		}
	}

	finalRules := make([]any, 0, len(userRules)+1)
	finalRules = append(finalRules, apiRule)
	finalRules = append(finalRules, userRules...)
	routing["rules"] = finalRules
	return routing, nil
}

func renderInbound(ib proto.InboundSpec, managedCertDirs ...string) (map[string]any, error) {
	managedCertDir := ""
	if len(managedCertDirs) > 0 {
		managedCertDir = managedCertDirs[0]
	}
	listen := ib.Listen
	if listen == "" {
		listen = "0.0.0.0"
	}

	baseSettings := make(map[string]any)
	if len(ib.Settings) > 0 {
		if err := json.Unmarshal(ib.Settings, &baseSettings); err != nil {
			return nil, fmt.Errorf("invalid settings JSON: %w", err)
		}
	}

	clients := make([]map[string]any, 0, len(ib.Users))
	switch ib.Protocol {
	case proto.ProtocolVLESS:
		if _, ok := baseSettings["decryption"]; !ok {
			baseSettings["decryption"] = "none"
		}
		delete(baseSettings, "encryption")
		for _, u := range ib.Users {
			c := map[string]any{
				"id":    u.UUID,
				"email": u.Email,
				"level": 0,
			}
			if u.Flow != "" {
				c["flow"] = u.Flow
			}
			clients = append(clients, c)
		}
		baseSettings["clients"] = clients

	case proto.ProtocolVMess:
		for _, u := range ib.Users {
			clients = append(clients, map[string]any{
				"id":    u.UUID,
				"email": u.Email,
				"level": 0,
			})
		}
		baseSettings["clients"] = clients

	case proto.ProtocolTrojan:
		for _, u := range ib.Users {
			pwd := u.Password
			if pwd == "" {
				pwd = u.UUID
			}
			clients = append(clients, map[string]any{
				"password": pwd,
				"email":    u.Email,
				"level":    0,
			})
		}
		baseSettings["clients"] = clients

	case proto.ProtocolSOCKS:
		// Never pass through raw authentication settings or unmanaged accounts.
		udp, _ := baseSettings["udp"].(bool)
		for _, u := range ib.Users {
			if u.Email == "" || u.Password == "" {
				return nil, fmt.Errorf("SOCKS5 requires a username and password")
			}
			clients = append(clients, map[string]any{"user": u.Email, "pass": u.Password})
		}
		baseSettings = map[string]any{"auth": "password", "accounts": clients, "udp": udp}

	case proto.ProtocolShadowsocks:
		method, _ := baseSettings["method"].(string)
		if method == "" {
			method = "chacha20-ietf-poly1305"
			baseSettings["method"] = method
		}
		if _, ok := baseSettings["network"]; !ok {
			baseSettings["network"] = "tcp,udp"
		}
		is2022 := len(method) >= 4 && method[:4] == "2022"
		if method == "2022-blake3-chacha20-poly1305" {
			// Xray only supports single-user mode for SS2022 ChaCha20.
			break
		}
		for _, u := range ib.Users {
			pwd := u.Password
			if pwd == "" {
				pwd = u.UUID
			}
			if is2022 {
				pwd = crypto.Shadowsocks2022UserKey(method, pwd)
			}
			c := map[string]any{
				"password": pwd,
				"email":    u.Email,
				"level":    0,
			}
			if !is2022 {
				c["method"] = method
			}
			clients = append(clients, c)
		}
		baseSettings["clients"] = clients

	default:
		return nil, fmt.Errorf("unsupported xray protocol %q", ib.Protocol)
	}

	out := map[string]any{
		"tag":      ib.Tag,
		"listen":   listen,
		"port":     ib.Port,
		"protocol": string(ib.Protocol),
		"settings": baseSettings,
	}

	if trimmedStream := strings.TrimSpace(string(ib.StreamSettings)); trimmedStream != "" && trimmedStream != "null" {
		var stream map[string]any
		if err := json.Unmarshal([]byte(trimmedStream), &stream); err != nil {
			return nil, fmt.Errorf("invalid streamSettings JSON: %w", err)
		}
		if len(stream) > 0 {
			if err := resolveManagedCertificate(stream, managedCertDir); err != nil {
				return nil, err
			}
			if err := validateXrayCertificatePaths(stream, managedCertDir); err != nil {
				return nil, err
			}
			out["streamSettings"] = stream
		}
	}
	if trimmedSniff := strings.TrimSpace(string(ib.Sniffing)); trimmedSniff != "" && trimmedSniff != "null" {
		var sniff map[string]any
		if err := json.Unmarshal([]byte(trimmedSniff), &sniff); err != nil {
			return nil, fmt.Errorf("invalid sniffing JSON: %w", err)
		}
		if len(sniff) > 0 {
			out["sniffing"] = sniff
		}
	} else {
		out["sniffing"] = map[string]any{
			"enabled":      true,
			"destOverride": []string{"http", "tls", "quic"},
		}
	}

	return out, nil
}

func resolveManagedCertificate(stream map[string]any, certDir string) error {
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	if tlsSettings == nil {
		return nil
	}
	id, _ := tlsSettings["managedCertificateId"].(string)
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	if !managedCertificateIDRE.MatchString(id) || certDir == "" {
		return fmt.Errorf("invalid or unavailable managed certificate %q", id)
	}
	certPath := filepath.Join(certDir, id, "fullchain.pem")
	keyPath := filepath.Join(certDir, id, "privkey.pem")
	if _, err := os.Stat(certPath); err != nil {
		return fmt.Errorf("managed certificate %q is missing on this node", id)
	}
	if _, err := os.Stat(keyPath); err != nil {
		return fmt.Errorf("managed certificate private key %q is missing on this node", id)
	}
	delete(tlsSettings, "managedCertificateId")
	tlsSettings["certificates"] = []any{map[string]any{"certificateFile": certPath, "keyFile": keyPath}}
	return nil
}

func allowedXrayCertDirs(managedCertDir string) []string {
	defaults := []string{"/etc/mcui/certs", "/etc/ssl", "/etc/letsencrypt", "/etc/pki", "/var/lib/mcui/certs"}
	return netutil.ParseEnvDirs("MCUI_ALLOWED_CERT_DIRS", defaults, managedCertDir)
}

func validateXrayCertificatePaths(stream map[string]any, managedCertDir string) error {
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	if tlsSettings == nil {
		return nil
	}
	allowed := allowedXrayCertDirs(managedCertDir)
	for _, key := range []string{"certificateFile", "keyFile"} {
		if v, _ := tlsSettings[key].(string); strings.TrimSpace(v) != "" {
			if _, err := netutil.ValidatePathInDirs(v, allowed); err != nil {
				return fmt.Errorf("invalid %s: %w", key, err)
			}
		}
	}
	certs, _ := tlsSettings["certificates"].([]any)
	for _, item := range certs {
		obj, _ := item.(map[string]any)
		if obj == nil {
			continue
		}
		for _, key := range []string{"certificateFile", "keyFile"} {
			if v, _ := obj[key].(string); strings.TrimSpace(v) != "" {
				if _, err := netutil.ValidatePathInDirs(v, allowed); err != nil {
					return fmt.Errorf("invalid %s: %w", key, err)
				}
			}
		}
	}
	return nil
}
