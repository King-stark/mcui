package singbox

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

type RenderOptions struct {
	APIPort        int
	UseV2RayAPI    bool
	UseClashAPI    bool
	ClashSecret    string
	CertDir        string
	ManagedCertDir string
}

var managedCertIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

type FullConfig struct {
	Log          map[string]any   `json:"log"`
	DNS          any              `json:"dns,omitempty"`
	Inbounds     []map[string]any `json:"inbounds"`
	Endpoints    []map[string]any `json:"endpoints,omitempty"`
	Outbounds    []map[string]any `json:"outbounds"`
	Route        map[string]any   `json:"route,omitempty"`
	Experimental map[string]any   `json:"experimental,omitempty"`
}

func RenderConfig(spec proto.DesiredCoreSpec, opts RenderOptions) ([]byte, string, error) {
	inbounds := make([]map[string]any, 0, len(spec.Inbounds))
	inboundTags := make([]string, 0, len(spec.Inbounds))
	userNames := make([]string, 0)
	userSeen := make(map[string]struct{})

	seenInboundTags := make(map[string]struct{}, len(spec.Inbounds))
	for _, ib := range spec.Inbounds {
		tag := strings.TrimSpace(ib.Tag)
		if tag != "" {
			if _, dup := seenInboundTags[tag]; dup {
				return nil, "", fmt.Errorf("duplicate inbound tag %q", tag)
			}
			seenInboundTags[tag] = struct{}{}
		}
		if _, err := decodeOptionalSection("sniffing", ib.Sniffing); err != nil {
			return nil, "", err
		}
		if skipInbound(ib) {
			continue
		}
		entries, err := renderInbound(ib, opts.CertDir, opts.ManagedCertDir)
		if err != nil {
			return nil, "", fmt.Errorf("inbound %q: %w", ib.Tag, err)
		}
		for _, entry := range entries {
			typ, _ := entry["type"].(string)
			if typ == "shadowtls" && len(entries) > 1 {
				// Avoid registering both shadowtls wrapper and inner shadowsocks-ss tags in v2ray_api stats.
				inbounds = append(inbounds, entry)
				continue
			}
			if tag, _ := entry["tag"].(string); tag != "" {
				inboundTags = append(inboundTags, tag)
			}
			inbounds = append(inbounds, entry)
		}
		for _, u := range ib.Users {
			if u.Email != "" {
				if _, ok := userSeen[u.Email]; !ok {
					userSeen[u.Email] = struct{}{}
					userNames = append(userNames, u.Email)
				}
			}
		}
	}

	outbounds, err := renderOutbounds(spec.Outbounds)
	if err != nil {
		return nil, "", fmt.Errorf("outbounds: %w", err)
	}
	endpoints, err := renderEndpoints(spec.Endpoints)
	if err != nil {
		return nil, "", fmt.Errorf("endpoints: %w", err)
	}
	routeCfg, err := renderRoute(spec.Routing)
	if err != nil {
		return nil, "", fmt.Errorf("route: %w", err)
	}
	if strings.TrimSpace(string(spec.RuleSet)) != "" && strings.TrimSpace(string(spec.RuleSet)) != "null" {
		var ruleSets []map[string]any
		if err := json.Unmarshal(spec.RuleSet, &ruleSets); err != nil || ruleSets == nil {
			return nil, "", errors.New("invalid rule_set JSON")
		}
		for i, rs := range ruleSets {
			if err := netutil.ValidateSingboxRuleSet(rs); err != nil {
				return nil, "", fmt.Errorf("rule_set[%d]: %w", i, err)
			}
		}
		routeCfg["rule_set"] = ruleSets
	}

	var experimental map[string]any
	if opts.APIPort > 0 {
		if opts.UseV2RayAPI {
			experimental = map[string]any{
				"v2ray_api": map[string]any{
					"listen": fmt.Sprintf("127.0.0.1:%d", opts.APIPort),
					"stats": map[string]any{
						"enabled":  true,
						"inbounds": inboundTags,
						"users":    userNames,
					},
				},
			}
		} else if opts.UseClashAPI {
			clashAPI := map[string]any{
				"external_controller": fmt.Sprintf("127.0.0.1:%d", opts.APIPort),
			}
			if opts.ClashSecret != "" {
				clashAPI["secret"] = opts.ClashSecret
			}
			experimental = map[string]any{
				"clash_api": clashAPI,
			}
		}
	}

	dnsCfg, err := decodeOptionalSection("dns", spec.DNS)
	if err != nil {
		return nil, "", err
	}

	cfg := FullConfig{
		Log: map[string]any{
			"level":     "warn",
			"timestamp": true,
		},
		DNS:          dnsCfg,
		Inbounds:     inbounds,
		Endpoints:    endpoints,
		Outbounds:    outbounds,
		Route:        routeCfg,
		Experimental: experimental,
	}

	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:16]), nil
}

func renderEndpoints(raw json.RawMessage) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	var endpoints []map[string]any
	if err := json.Unmarshal([]byte(trimmed), &endpoints); err != nil || endpoints == nil {
		return nil, errors.New("expected a JSON array")
	}
	seen := make(map[string]struct{}, len(endpoints))
	for i, endpoint := range endpoints {
		tag := strings.TrimSpace(strField(endpoint, "tag", ""))
		typ := strings.TrimSpace(strField(endpoint, "type", ""))
		if tag == "" || typ == "" {
			return nil, fmt.Errorf("endpoint[%d] requires tag and type", i)
		}
		if _, exists := seen[tag]; exists {
			return nil, fmt.Errorf("duplicate endpoint tag %q", tag)
		}
		seen[tag] = struct{}{}
	}
	return endpoints, nil
}

func skipInbound(ib proto.InboundSpec) bool {
	if ib.Protocol == proto.ProtocolShadowsocks || ib.Protocol == proto.ProtocolSOCKS {
		return len(ib.Users) == 0
	}
	return false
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

func renderOutbounds(raw json.RawMessage) ([]map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return []map[string]any{
			{
				"type": "direct",
				"tag":  "direct",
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
		tag := strings.TrimSpace(strField(ob, "tag", ""))
		if tag == "" {
			return nil, fmt.Errorf("outbound[%d] missing tag", i)
		}
		if _, dup := seen[tag]; dup {
			return nil, fmt.Errorf("duplicate outbound tag %q", tag)
		}
		seen[tag] = struct{}{}
		typ := strings.TrimSpace(strField(ob, "type", ""))
		if typ == "" {
			return nil, fmt.Errorf("outbound %q missing type", tag)
		}
	}
	return outbounds, nil
}

func renderRoute(raw json.RawMessage) (map[string]any, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]any{
			"rules": []map[string]any{
				{"action": "sniff"},
				{"ip_is_private": true, "action": "reject"},
			},
			"final": "direct",
		}, nil
	}
	var route map[string]any
	if err := json.Unmarshal([]byte(trimmed), &route); err != nil || route == nil {
		return nil, fmt.Errorf("invalid route JSON")
	}
	return route, nil
}

func renderInbound(ib proto.InboundSpec, certDir, managedCertDir string) ([]map[string]any, error) {
	listen := strings.TrimSpace(ib.Listen)
	if listen == "" {
		listen = "0.0.0.0"
	}

	settings := make(map[string]any)
	if len(ib.Settings) > 0 {
		if err := json.Unmarshal(ib.Settings, &settings); err != nil {
			return nil, fmt.Errorf("invalid settings JSON: %w", err)
		}
	}

	stream := make(map[string]any)
	if len(ib.StreamSettings) > 0 {
		if err := json.Unmarshal(ib.StreamSettings, &stream); err != nil {
			return nil, fmt.Errorf("invalid streamSettings JSON: %w", err)
		}
	}
	if err := resolveManagedCertificate(stream, managedCertDir); err != nil {
		return nil, err
	}

	network := strings.ToLower(strField(stream, "network", "tcp"))
	security := strings.ToLower(strField(stream, "security", "none"))

	switch ib.Protocol {
	case proto.ProtocolHysteria2:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			users = append(users, map[string]any{
				"name":     u.Email,
				"password": userPassword(u),
			})
		}
		out := map[string]any{
			"type":        "hysteria2",
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		if up := intField(settings, "upMbps", "up_mbps"); up > 0 {
			out["up_mbps"] = up
		}
		if down := intField(settings, "downMbps", "down_mbps"); down > 0 {
			out["down_mbps"] = down
		}
		if boolField(settings, "ignoreClientBandwidth", "ignore_client_bandwidth") {
			out["ignore_client_bandwidth"] = true
		}
		obfsType := strField(settings, "obfsType", "")
		obfsPass := strField(settings, "obfsPassword", "")
		if obfsObj, ok := settings["obfs"].(map[string]any); ok {
			if obfsType == "" {
				obfsType = strField(obfsObj, "type", "")
			}
			if obfsPass == "" {
				obfsPass = strField(obfsObj, "password", "")
			}
		}
		if obfsType != "" {
			out["obfs"] = map[string]any{
				"type":     obfsType,
				"password": obfsPass,
			}
		}
		if masq, ok := settings["masquerade"]; ok && masq != nil && masq != "" {
			if err := netutil.ValidateHysteria2Masquerade(masq); err != nil {
				return nil, err
			}
			out["masquerade"] = masq
		}
		tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, true, []string{"h3"})
		if err != nil {
			return nil, err
		}
		out["tls"] = tlsObj
		return []map[string]any{out}, nil

	case proto.ProtocolTUIC:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			users = append(users, map[string]any{
				"name":     u.Email,
				"uuid":     u.UUID,
				"password": userPassword(u),
			})
		}
		cc := strField(settings, "congestionControl", strField(settings, "congestion_control", "bbr"))
		out := map[string]any{
			"type":               "tuic",
			"tag":                ib.Tag,
			"listen":             listen,
			"listen_port":        ib.Port,
			"users":              users,
			"congestion_control": cc,
		}
		if boolField(settings, "zeroRttHandshake", "zero_rtt_handshake") {
			out["zero_rtt_handshake"] = true
		}
		if authTimeout := strField(settings, "authTimeout", strField(settings, "auth_timeout", "")); authTimeout != "" {
			out["auth_timeout"] = authTimeout
		}
		if heartbeat := strField(settings, "heartbeat", ""); heartbeat != "" {
			out["heartbeat"] = heartbeat
		}
		tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, true, []string{"h3"})
		if err != nil {
			return nil, err
		}
		out["tls"] = tlsObj
		return []map[string]any{out}, nil

	case proto.ProtocolAnyTLS:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			users = append(users, map[string]any{
				"name":     u.Email,
				"password": userPassword(u),
			})
		}
		out := map[string]any{
			"type":        "anytls",
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		if ps, ok := settings["paddingScheme"]; ok && ps != nil {
			out["padding_scheme"] = ps
		} else if ps, ok := settings["padding_scheme"]; ok && ps != nil {
			out["padding_scheme"] = ps
		}
		tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, true, nil)
		if err != nil {
			return nil, err
		}
		out["tls"] = tlsObj
		return []map[string]any{out}, nil

	case proto.ProtocolNaive, proto.ProtocolSOCKS:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			if ib.Protocol == proto.ProtocolSOCKS && (u.Email == "" || u.Password == "") {
				return nil, errors.New("SOCKS5 requires a username and password")
			}
			users = append(users, map[string]any{
				"username": u.Email,
				"password": userPassword(u),
			})
		}
		out := map[string]any{
			"type":        string(ib.Protocol),
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		if ib.Protocol == proto.ProtocolSOCKS {
			return []map[string]any{out}, nil
		}
		tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, true, nil)
		if err != nil {
			return nil, err
		}
		out["tls"] = tlsObj
		return []map[string]any{out}, nil

	case proto.ProtocolVLESS:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			entry := map[string]any{
				"name": u.Email,
				"uuid": u.UUID,
			}
			if u.Flow != "" && (network == "" || network == "tcp") {
				entry["flow"] = u.Flow
			}
			users = append(users, entry)
		}
		out := map[string]any{
			"type":        "vless",
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		tr, err := renderTransport(network, stream)
		if err != nil {
			return nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		if security == "tls" || security == "reality" {
			tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, false, nil)
			if err != nil {
				return nil, err
			}
			out["tls"] = tlsObj
		}
		return []map[string]any{out}, nil

	case proto.ProtocolTrojan:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			users = append(users, map[string]any{
				"name":     u.Email,
				"password": userPassword(u),
			})
		}
		out := map[string]any{
			"type":        "trojan",
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		tr, err := renderTransport(network, stream)
		if err != nil {
			return nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		if security == "tls" || security == "reality" {
			tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, false, nil)
			if err != nil {
				return nil, err
			}
			out["tls"] = tlsObj
		}
		return []map[string]any{out}, nil

	case proto.ProtocolVMess:
		users := make([]map[string]any, 0, len(ib.Users))
		for _, u := range ib.Users {
			users = append(users, map[string]any{
				"name":    u.Email,
				"uuid":    u.UUID,
				"alterId": 0,
			})
		}
		out := map[string]any{
			"type":        "vmess",
			"tag":         ib.Tag,
			"listen":      listen,
			"listen_port": ib.Port,
			"users":       users,
		}
		tr, err := renderTransport(network, stream)
		if err != nil {
			return nil, err
		}
		if tr != nil {
			out["transport"] = tr
		}
		if security == "tls" {
			tlsObj, err := renderTLS(ib.Tag, security, stream, certDir, managedCertDir, false, nil)
			if err != nil {
				return nil, err
			}
			out["tls"] = tlsObj
		}
		return []map[string]any{out}, nil

	case proto.ProtocolShadowsocks:
		method := strField(settings, "method", "2022-blake3-aes-128-gcm")
		serverPwd := strField(settings, "password", "")
		is2022 := strings.HasPrefix(method, "2022-blake3-")
		is2022Multi := method == "2022-blake3-aes-128-gcm" || method == "2022-blake3-aes-256-gcm"

		ssInbound := map[string]any{
			"type":   "shadowsocks",
			"tag":    ib.Tag,
			"method": method,
		}
		if is2022Multi {
			ssInbound["password"] = serverPwd
			users := make([]map[string]any, 0, len(ib.Users))
			for _, u := range ib.Users {
				users = append(users, map[string]any{
					"name":     u.Email,
					"password": crypto.Shadowsocks2022UserKey(method, userPassword(u)),
				})
			}
			ssInbound["users"] = users
		} else if is2022 {
			ssInbound["password"] = serverPwd
		} else {
			if serverPwd == "" && len(ib.Users) > 0 {
				serverPwd = userPassword(ib.Users[0])
			}
			ssInbound["password"] = serverPwd
		}

		if security == "shadowtls" {
			stMap, _ := stream["shadowtlsSettings"].(map[string]any)
			if stMap == nil {
				if rawST, ok := settings["shadowtls"].(map[string]any); ok {
					stMap = rawST
				}
			}
			handshakeServer := strField(stMap, "handshakeServer", strField(stMap, "server", "gateway.icloud.com"))
			handshakePort := intField(stMap, "handshakePort", "server_port")
			if handshakePort <= 0 {
				handshakePort = 443
			}
			strictMode := true
			if v, ok := stMap["strictMode"].(bool); ok {
				strictMode = v
			} else if v, ok := stMap["strict_mode"].(bool); ok {
				strictMode = v
			}

			ssTag := ib.Tag + "-ss"
			ssInbound["tag"] = ssTag

			stUsers := make([]map[string]any, 0, len(ib.Users))
			for _, u := range ib.Users {
				stUsers = append(stUsers, map[string]any{
					"name":     u.Email,
					"password": userPassword(u),
				})
			}
			stInbound := map[string]any{
				"type":        "shadowtls",
				"tag":         ib.Tag,
				"listen":      listen,
				"listen_port": ib.Port,
				"version":     3,
				"users":       stUsers,
				"handshake": map[string]any{
					"server":      handshakeServer,
					"server_port": handshakePort,
				},
				"strict_mode": strictMode,
				"detour":      ssTag,
			}
			return []map[string]any{ssInbound, stInbound}, nil
		}

		ssInbound["listen"] = listen
		ssInbound["listen_port"] = ib.Port
		if netStr := strings.ToLower(strField(settings, "network", "")); netStr == "tcp" || netStr == "udp" {
			ssInbound["network"] = netStr
		}
		return []map[string]any{ssInbound}, nil

	default:
		return nil, fmt.Errorf("unsupported sing-box protocol %q", ib.Protocol)
	}
}

func resolveManagedCertificate(stream map[string]any, certDir string) error {
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	if tlsSettings == nil {
		return nil
	}
	id := strings.TrimSpace(strField(tlsSettings, "managedCertificateId", ""))
	if id == "" {
		return nil
	}
	if !managedCertIDRE.MatchString(id) || certDir == "" {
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
	tlsSettings["certificatePath"] = certPath
	tlsSettings["keyPath"] = keyPath
	return nil
}

func renderTransport(network string, stream map[string]any) (map[string]any, error) {
	switch network {
	case "", "tcp", "raw":
		return nil, nil
	case "ws":
		wsMap, _ := stream["wsSettings"].(map[string]any)
		tr := map[string]any{
			"type": "ws",
			"path": strField(wsMap, "path", "/"),
		}
		headers := make(map[string]any)
		if hdrs, ok := wsMap["headers"].(map[string]any); ok {
			for k, v := range hdrs {
				headers[k] = v
			}
		}
		if h := strField(wsMap, "host", ""); h != "" {
			headers["Host"] = h
		}
		if len(headers) > 0 {
			tr["headers"] = headers
		}
		return tr, nil
	case "grpc":
		gMap, _ := stream["grpcSettings"].(map[string]any)
		return map[string]any{
			"type":         "grpc",
			"service_name": strField(gMap, "serviceName", "grpc"),
		}, nil
	case "httpupgrade":
		huMap, _ := stream["httpupgradeSettings"].(map[string]any)
		tr := map[string]any{
			"type": "httpupgrade",
			"path": strField(huMap, "path", "/"),
		}
		if h := strField(huMap, "host", ""); h != "" {
			tr["host"] = h
		}
		return tr, nil
	case "http":
		hMap, _ := stream["httpSettings"].(map[string]any)
		tr := map[string]any{
			"type": "http",
			"path": strField(hMap, "path", "/"),
		}
		if hosts := extractStringSlice(hMap["host"]); len(hosts) > 0 {
			tr["host"] = hosts
		} else if h := strField(hMap, "host", ""); h != "" {
			tr["host"] = []string{h}
		}
		return tr, nil
	default:
		return nil, fmt.Errorf("sing-box does not support %q transport", network)
	}
}

func renderTLS(tag, security string, stream map[string]any, certDir, managedCertDir string, requireTLS bool, defaultALPN []string) (map[string]any, error) {
	if security == "reality" {
		rMap, _ := stream["realitySettings"].(map[string]any)
		if rMap == nil {
			return nil, fmt.Errorf("realitySettings required for reality security")
		}
		sni := strField(rMap, "serverName", "")
		if sni == "" {
			if names, ok := rMap["serverNames"].([]any); ok && len(names) > 0 {
				if first, ok := names[0].(string); ok {
					sni = first
				}
			}
		}
		dest := strField(rMap, "dest", strField(rMap, "target", ""))
		handshakeHost, handshakePort := splitHostPortDefault(dest, sni, 443)
		if handshakeHost == "" {
			handshakeHost = "www.microsoft.com"
		}
		if sni == "" {
			sni = handshakeHost
		}
		privKey := strField(rMap, "privateKey", "")
		shortIDs := extractStringSlice(rMap["shortIds"])
		if len(shortIDs) == 0 {
			if sid := strField(rMap, "shortId", ""); sid != "" {
				shortIDs = []string{sid}
			}
		}
		reality := map[string]any{
			"enabled": true,
			"handshake": map[string]any{
				"server":      handshakeHost,
				"server_port": handshakePort,
			},
			"private_key": privKey,
		}
		if len(shortIDs) > 0 {
			reality["short_id"] = shortIDs
		}
		if diff := intField(rMap, "maxTimeDiff", "max_time_difference"); diff > 0 {
			reality["max_time_difference"] = fmt.Sprintf("%dms", diff)
		}
		return map[string]any{
			"enabled":     true,
			"server_name": sni,
			"reality":     reality,
		}, nil
	}

	if security != "tls" && !requireTLS {
		return nil, nil
	}

	tlsMap, _ := stream["tlsSettings"].(map[string]any)
	tlsObj := map[string]any{
		"enabled": true,
	}
	sni := strField(tlsMap, "serverName", strField(tlsMap, "server_name", ""))
	if sni != "" {
		tlsObj["server_name"] = sni
	}

	alpn := extractStringSlice(tlsMap["alpn"])
	if len(alpn) == 0 && len(defaultALPN) > 0 {
		alpn = defaultALPN
	}
	if len(alpn) > 0 {
		tlsObj["alpn"] = alpn
	}

	certPath := strField(tlsMap, "certificatePath", strField(tlsMap, "certificate_path", ""))
	keyPath := strField(tlsMap, "keyPath", strField(tlsMap, "key_path", ""))
	if certs, ok := tlsMap["certificates"].([]any); ok && len(certs) > 0 {
		if first, ok := certs[0].(map[string]any); ok {
			if certPath == "" {
				certPath = strField(first, "certificateFile", "")
			}
			if keyPath == "" {
				keyPath = strField(first, "keyFile", "")
			}
		}
	}

	if certPath != "" && keyPath != "" {
		allowed := allowedSingboxCertDirs(certDir, managedCertDir)
		cleanCert, err := netutil.ValidatePathInDirs(certPath, allowed)
		if err != nil {
			return nil, fmt.Errorf("invalid certificate_path: %w", err)
		}
		cleanKey, err := netutil.ValidatePathInDirs(keyPath, allowed)
		if err != nil {
			return nil, fmt.Errorf("invalid key_path: %w", err)
		}
		tlsObj["certificate_path"] = cleanCert
		tlsObj["key_path"] = cleanKey
	} else if cert, hasCert := tlsMap["certificate"]; hasCert && cert != nil {
		tlsObj["certificate"] = cert
		if key, hasKey := tlsMap["key"]; hasKey && key != nil {
			tlsObj["key"] = key
		}
	} else if acme, hasAcme := tlsMap["acme"]; hasAcme && acme != nil {
		if acmeMap, ok := acme.(map[string]any); ok {
			if dataDir := strField(acmeMap, "data_directory", ""); dataDir != "" {
				allowed := allowedSingboxCertDirs(certDir, managedCertDir)
				if _, err := netutil.ValidatePathInDirs(dataDir, allowed); err != nil {
					return nil, fmt.Errorf("invalid acme data_directory: %w", err)
				}
			}
		}
		tlsObj["acme"] = acme
	} else if boolField(tlsMap, "selfSigned", "self_signed") {
		if certDir == "" {
			return nil, fmt.Errorf("self-signed TLS requires certificate storage directory")
		}
		cPath, kPath, err := ensureSelfSignedCert(certDir, tag, sni)
		if err != nil {
			return nil, fmt.Errorf("generate self-signed cert: %w", err)
		}
		tlsObj["certificate_path"] = cPath
		tlsObj["key_path"] = kPath
	} else if requireTLS {
		return nil, fmt.Errorf("TLS certificate_path and key_path (or selfSigned) are required")
	}

	return tlsObj, nil
}

func allowedSingboxCertDirs(certDir, managedCertDir string) []string {
	defaults := []string{"/etc/mcui/certs", "/etc/ssl", "/etc/letsencrypt", "/etc/pki", "/var/lib/mcui/certs"}
	return netutil.ParseEnvDirs("MCUI_ALLOWED_CERT_DIRS", defaults, certDir, managedCertDir)
}

func ensureSelfSignedCert(certDir, tag, sni string) (string, string, error) {
	if err := os.MkdirAll(certDir, 0o700); err != nil {
		return "", "", err
	}
	safeTag := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, tag)
	if safeTag == "" {
		safeTag = "inbound"
	}
	certPath := filepath.Join(certDir, safeTag+".crt")
	keyPath := filepath.Join(certDir, safeTag+".key")

	cn := strings.TrimSpace(sni)
	if cn == "" {
		cn = "localhost"
	}
	cnBare := strings.Trim(cn, "[]")

	if certPEM, err1 := os.ReadFile(certPath); err1 == nil && len(certPEM) > 0 {
		if st2, err2 := os.Stat(keyPath); err2 == nil && st2.Size() > 0 {
			if block, _ := pem.Decode(certPEM); block != nil {
				if existing, perr := x509.ParseCertificate(block.Bytes); perr == nil {
					if time.Now().Add(30*24*time.Hour).Before(existing.NotAfter) && existing.VerifyHostname(cnBare) == nil {
						return certPath, keyPath, nil
					}
				}
			}
		}
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cnBare},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(10 * 365 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip := net.ParseIP(cnBare); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{cnBare}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return "", "", err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return "", "", err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	if err := os.WriteFile(certPath, certPEM, 0o600); err != nil {
		return "", "", err
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return "", "", err
	}
	return certPath, keyPath, nil
}

func splitHostPortDefault(dest, fallbackHost string, defaultPort int) (string, int) {
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return fallbackHost, defaultPort
	}
	if host, portStr, err := net.SplitHostPort(dest); err == nil {
		if p, perr := strconv.Atoi(portStr); perr == nil && p > 0 && p <= 65535 {
			return host, p
		}
		return host, defaultPort
	}
	return strings.Trim(dest, "[]"), defaultPort
}

func userPassword(u proto.InboundUserSpec) string {
	if u.Password != "" {
		return u.Password
	}
	return u.UUID
}

func strField(m map[string]any, key, fallback string) string {
	if m == nil {
		return fallback
	}
	if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}

func intField(m map[string]any, keys ...string) int {
	if m == nil {
		return 0
	}
	for _, key := range keys {
		switch v := m[key].(type) {
		case float64:
			return int(v)
		case int:
			return v
		case int64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return n
			}
		}
	}
	return 0
}

func boolField(m map[string]any, keys ...string) bool {
	if m == nil {
		return false
	}
	for _, key := range keys {
		if v, ok := m[key].(bool); ok {
			return v
		}
	}
	return false
}

func extractStringSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok {
		if ss, ok := raw.([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
