package sub

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
)

// buildClashConfig renders a single-node Clash / Mihomo YAML proxy item
// suitable for pasting under `proxies:`. Returns "" when the inbound uses
// a protocol or transport unsupported by Clash / Mihomo.
func buildClashConfig(ib model.Inbound, cl model.Client, host, flow, remark string) string {
	server := strings.Trim(strings.TrimSpace(host), "[]")
	if server == "" {
		return ""
	}

	var stream map[string]any
	_ = json.Unmarshal([]byte(ib.StreamSettings), &stream)
	var settings map[string]any
	_ = json.Unmarshal([]byte(ib.Settings), &settings)

	network := strings.ToLower(strField(stream, "network", "tcp"))
	security := strings.ToLower(strField(stream, "security", "none"))

	var lines []string
	addKV := func(indent int, key, val string) {
		lines = append(lines, fmt.Sprintf("%s%s: %s", strings.Repeat("  ", indent), key, val))
	}

	switch ib.Protocol {
	case proto.ProtocolMieru:
		transport := strings.ToUpper(network)
		if transport == "" {
			transport = "TCP"
		}
		if transport != "TCP" && transport != "UDP" {
			return ""
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "mieru")
		addKV(1, "server", yamlString(server))
		if portRange := strField(settings, "portRange", ""); portRange != "" {
			addKV(1, "port-range", yamlQuoted(portRange))
		} else {
			addKV(1, "port", strconv.Itoa(ib.Port))
		}
		addKV(1, "transport", transport)
		addKV(1, "username", yamlQuoted(cl.Email))
		addKV(1, "password", yamlQuoted(cl.Password))
		addKV(1, "udp", "true")
		if v := strField(settings, "multiplexing", ""); v != "" {
			addKV(1, "multiplexing", yamlString(v))
		}
		if v := strField(settings, "handshakeMode", ""); v != "" {
			addKV(1, "handshake-mode", yamlString(v))
		}
		if v := strField(settings, "clientTrafficPattern", ""); v != "" {
			addKV(1, "traffic-pattern", yamlQuoted(v))
		}
		return strings.Join(lines, "\n")

	case proto.ProtocolSOCKS:
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "socks5")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "username", yamlQuoted(cl.Email))
		addKV(1, "password", yamlQuoted(cl.Password))
		addKV(1, "udp", strconv.FormatBool(ib.CoreType == proto.CoreSingbox || boolField(settings, "udp")))
		return strings.Join(lines, "\n")

	case proto.ProtocolVLESS:
		if enc := strField(settings, "encryption", "none"); enc != "" && enc != "none" {
			return ""
		}
		if !isClashTransportSupported(network) {
			return ""
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "vless")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "uuid", yamlString(cl.UUID))
		addKV(1, "udp", "true")
		if flow != "" {
			addKV(1, "flow", yamlString(flow))
		}
		appendClashTransportAndSecurity(&lines, "servername", network, security, stream)
		return strings.Join(lines, "\n")

	case proto.ProtocolVMess:
		if !isClashTransportSupported(network) || security == "reality" {
			return ""
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "vmess")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "uuid", yamlString(cl.UUID))
		addKV(1, "alterId", "0")
		addKV(1, "cipher", "auto")
		addKV(1, "udp", "true")
		appendClashTransportAndSecurity(&lines, "servername", network, security, stream)
		return strings.Join(lines, "\n")

	case proto.ProtocolTrojan:
		if !isClashTransportSupported(network) {
			return ""
		}
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "trojan")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "password", yamlQuoted(pwd))
		addKV(1, "udp", "true")
		appendClashTransportAndSecurity(&lines, "sni", network, security, stream)
		return strings.Join(lines, "\n")

	case proto.ProtocolHysteria2:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "hysteria2")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		if hopPorts := strField(settings, "hopPorts", ""); hopPorts != "" {
			addKV(1, "ports", yamlQuoted(hopPorts))
		}
		addKV(1, "password", yamlQuoted(pwd))
		if up := intField(settings, "upMbps", "up_mbps"); up > 0 {
			addKV(1, "up", yamlQuoted(fmt.Sprintf("%d Mbps", up)))
		}
		if down := intField(settings, "downMbps", "down_mbps"); down > 0 {
			addKV(1, "down", yamlQuoted(fmt.Sprintf("%d Mbps", down)))
		}
		obfsType := strField(settings, "obfsType", "")
		obfsPwd := strField(settings, "obfsPassword", "")
		if obfsMap, ok := settings["obfs"].(map[string]any); ok {
			if obfsType == "" {
				obfsType = strField(obfsMap, "type", "")
			}
			if obfsPwd == "" {
				obfsPwd = strField(obfsMap, "password", "")
			}
		}
		if obfsType != "" {
			addKV(1, "obfs", yamlString(obfsType))
			if obfsPwd != "" {
				addKV(1, "obfs-password", yamlQuoted(obfsPwd))
			}
		}
		if sni := tlsSNI(stream); sni != "" {
			addKV(1, "sni", yamlString(sni))
		}
		if tlsInsecure(stream) {
			addKV(1, "skip-cert-verify", "true")
		}
		lines = append(lines, "  alpn:", "    - h3")
		return strings.Join(lines, "\n")

	case proto.ProtocolTUIC:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "tuic")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "uuid", yamlString(cl.UUID))
		addKV(1, "password", yamlQuoted(pwd))
		if sni := tlsSNI(stream); sni != "" {
			addKV(1, "sni", yamlString(sni))
		}
		cc := strField(settings, "congestionControl", strField(settings, "congestion_control", "bbr"))
		addKV(1, "congestion-controller", yamlString(cc))
		mode := strField(settings, "udpRelayMode", strField(settings, "udp_relay_mode", "native"))
		addKV(1, "udp-relay-mode", yamlString(mode))
		if boolField(settings, "zeroRttHandshake", "zero_rtt_handshake") {
			addKV(1, "reduce-rtt", "true")
		}
		if tlsInsecure(stream) {
			addKV(1, "skip-cert-verify", "true")
		}
		lines = append(lines, "  alpn:", "    - h3")
		return strings.Join(lines, "\n")

	case proto.ProtocolAnyTLS:
		pwd := cl.Password
		if pwd == "" {
			pwd = cl.UUID
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "anytls")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "password", yamlQuoted(pwd))
		addKV(1, "client-fingerprint", "chrome")
		addKV(1, "udp", "true")
		if sni := tlsSNI(stream); sni != "" {
			addKV(1, "sni", yamlString(sni))
		}
		if tlsInsecure(stream) {
			addKV(1, "skip-cert-verify", "true")
		}
		return strings.Join(lines, "\n")

	case proto.ProtocolShadowsocks:
		method := strField(settings, "method", "chacha20-ietf-poly1305")
		rawPwd := cl.Password
		if rawPwd == "" {
			rawPwd = cl.UUID
		}
		pwd := rawPwd
		if strings.HasPrefix(method, "2022-blake3-") {
			serverKey := strField(settings, "password", "")
			if serverKey == "" {
				return ""
			}
			if method == "2022-blake3-chacha20-poly1305" {
				pwd = serverKey
			} else {
				pwd = serverKey + ":" + crypto.Shadowsocks2022UserKey(method, rawPwd)
			}
		} else if serverPwd := strField(settings, "password", ""); serverPwd != "" && ib.CoreType == proto.CoreSingbox {
			pwd = serverPwd
		}
		lines = append(lines, "- name: "+yamlString(remark))
		addKV(1, "type", "ss")
		addKV(1, "server", yamlString(server))
		addKV(1, "port", strconv.Itoa(ib.Port))
		addKV(1, "cipher", yamlString(method))
		addKV(1, "password", yamlQuoted(pwd))
		addKV(1, "udp", "true")
		if security == "shadowtls" {
			stMap := shadowtlsMap(settings, stream)
			stHost := strField(stMap, "handshakeServer", strField(stMap, "server", "gateway.icloud.com"))
			addKV(1, "plugin", "shadow-tls")
			lines = append(lines, "  plugin-opts:")
			addKV(2, "host", yamlString(stHost))
			addKV(2, "password", yamlQuoted(rawPwd))
			addKV(2, "version", "3")
		} else {
			addKV(1, "udp-over-tcp", "true")
		}
		return strings.Join(lines, "\n")
	}

	return ""
}

// BuildClashYAML renders a complete Mihomo / Clash YAML profile from a SubscriptionBundle,
// safely omitting nodes unsupported by Clash or excluded via skipProtocols.
func BuildClashYAML(bundle *SubscriptionBundle, skipProtocols map[string]bool) string {
	var proxyBlocks []string
	var proxyNames []string
	for _, item := range bundle.LinkItems {
		if item.ClashConfig == "" {
			continue
		}
		if skipProtocols[strings.ToLower(string(item.Protocol))] {
			continue
		}
		firstLine, _, _ := strings.Cut(item.ClashConfig, "\n")
		name := strings.TrimSpace(strings.TrimPrefix(firstLine, "- name:"))
		proxyNames = append(proxyNames, name)
		for _, line := range strings.Split(item.ClashConfig, "\n") {
			proxyBlocks = append(proxyBlocks, "  "+line)
		}
	}

	tpl := renderTemplate(bundle.Template, "clash", proxyNames)
	override, _ := parseClashOverride(bundle.ClashOverride) // Ignore invalid stored overrides in full.
	var b strings.Builder
	override.writeHeader(&b, tpl.MixedPort)
	b.WriteString("proxies:\n")
	if len(proxyBlocks) > 0 {
		b.WriteString(strings.Join(proxyBlocks, "\n"))
		b.WriteByte('\n')
	}
	b.WriteString("proxy-groups:\n")
	b.WriteString("  - name: " + yamlString(tpl.GroupName) + "\n")
	b.WriteString("    type: select\n")
	b.WriteString("    proxies:\n")
	if len(proxyNames) > 0 {
		b.WriteString("      - Auto\n")
		for _, n := range proxyNames {
			b.WriteString("      - " + n + "\n")
		}
	}
	b.WriteString("      - DIRECT\n")
	if len(proxyNames) > 0 {
		b.WriteString("  - name: Auto\n")
		b.WriteString("    type: url-test\n")
		b.WriteString("    url: " + tpl.TestURL + "\n")
		fmt.Fprintf(&b, "    interval: %d\n", tpl.IntervalSeconds)
		b.WriteString("    proxies:\n")
		for _, n := range proxyNames {
			b.WriteString("      - " + n + "\n")
		}
	}
	b.WriteString("rules:\n")
	for _, rule := range override.rules {
		b.WriteString("  - " + yamlQuoted(rule) + "\n")
	}
	if !override.replace {
		b.WriteString("  - MATCH," + tpl.GroupName + "\n")
	}
	return b.String()
}

func intField(m map[string]any, keys ...string) int {
	if m == nil {
		return 0
	}
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int(v)
		case int:
			return v
		}
	}
	return 0
}

func boolField(m map[string]any, keys ...string) bool {
	if m == nil {
		return false
	}
	for _, k := range keys {
		if v, ok := m[k].(bool); ok {
			return v
		}
	}
	return false
}

func isClashTransportSupported(network string) bool {
	switch network {
	case "", "tcp", "ws", "grpc", "httpupgrade":
		return true
	default:
		return false
	}
}

func appendClashTransportAndSecurity(lines *[]string, sniKey, network, security string, stream map[string]any) {
	addKV := func(indent int, key, val string) {
		*lines = append(*lines, fmt.Sprintf("%s%s: %s", strings.Repeat("  ", indent), key, val))
	}

	clashNet := network
	if clashNet == "" {
		clashNet = "tcp"
	}
	if clashNet == "httpupgrade" {
		clashNet = "ws"
	}
	addKV(1, "network", clashNet)

	switch security {
	case "tls":
		if sniKey != "sni" {
			addKV(1, "tls", "true")
		}
		if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
			if sni := strField(tlsMap, "serverName", ""); sni != "" {
				addKV(1, sniKey, yamlString(sni))
			}
			if fp := strField(tlsMap, "fingerprint", ""); fp != "" {
				addKV(1, "client-fingerprint", yamlString(fp))
			}
			if tlsInsecure(stream) {
				addKV(1, "skip-cert-verify", "true")
			}
			if list, ok := tlsMap["alpn"].([]any); ok && len(list) > 0 {
				var alpnVals []string
				for _, item := range list {
					if sv, ok := item.(string); ok && strings.TrimSpace(sv) != "" {
						alpnVals = append(alpnVals, strings.TrimSpace(sv))
					}
				}
				if len(alpnVals) > 0 {
					*lines = append(*lines, "  alpn:")
					for _, a := range alpnVals {
						*lines = append(*lines, "    - "+yamlString(a))
					}
				}
			}
		}
	case "reality":
		if sniKey != "sni" {
			addKV(1, "tls", "true")
		}
		if rMap, ok := stream["realitySettings"].(map[string]any); ok {
			sni := strField(rMap, "serverName", "")
			if sni == "" {
				if names, ok := rMap["serverNames"].([]any); ok && len(names) > 0 {
					if first, ok := names[0].(string); ok {
						sni = first
					}
				}
			}
			if sni != "" {
				addKV(1, sniKey, yamlString(sni))
			}
			fp := strField(rMap, "fingerprint", "chrome")
			addKV(1, "client-fingerprint", yamlString(fp))

			pbk := strField(rMap, "publicKey", "")
			sid := strField(rMap, "shortId", "")
			if sid == "" {
				if sids, ok := rMap["shortIds"].([]any); ok && len(sids) > 0 {
					if first, ok := sids[0].(string); ok {
						sid = first
					}
				}
			}
			if pbk != "" || sid != "" {
				*lines = append(*lines, "  reality-opts:")
				if pbk != "" {
					addKV(2, "public-key", yamlQuoted(pbk))
				}
				if sid != "" {
					addKV(2, "short-id", yamlQuoted(sid))
				}
				addKV(2, "support-x25519mlkem768", "true")
			}
		}
	}

	switch network {
	case "ws":
		if wsMap, ok := stream["wsSettings"].(map[string]any); ok {
			path := strField(wsMap, "path", "")
			wsHost := strField(wsMap, "host", "")
			if wsHost == "" {
				if hdrs, ok := wsMap["headers"].(map[string]any); ok {
					wsHost = strField(hdrs, "Host", "")
				}
			}
			if path != "" || wsHost != "" {
				*lines = append(*lines, "  ws-opts:")
				if path != "" {
					addKV(2, "path", yamlString(path))
				}
				if wsHost != "" {
					*lines = append(*lines, "    headers:")
					addKV(3, "Host", yamlString(wsHost))
				}
			}
		}
	case "httpupgrade":
		if huMap, ok := stream["httpupgradeSettings"].(map[string]any); ok {
			path := strField(huMap, "path", "/")
			huHost := strField(huMap, "host", "")
			*lines = append(*lines, "  ws-opts:")
			addKV(2, "path", yamlString(path))
			if huHost != "" {
				*lines = append(*lines, "    headers:")
				addKV(3, "Host", yamlString(huHost))
			}
			addKV(2, "v2ray-http-upgrade", "true")
		}
	case "grpc":
		if gMap, ok := stream["grpcSettings"].(map[string]any); ok {
			if sn := strField(gMap, "serviceName", ""); sn != "" {
				*lines = append(*lines, "  grpc-opts:")
				addKV(2, "grpc-service-name", yamlString(sn))
			}
		}
	}
}

func yamlString(s string) string {
	if isPlainSafeYAML(s) {
		return s
	}
	return yamlQuoted(s)
}

func yamlQuoted(s string) string {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			return strconv.Quote(s)
		}
	}
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func isPlainSafeYAML(s string) bool {
	if s == "" {
		return false
	}
	switch strings.ToLower(s) {
	case "true", "false", "null", "~", "yes", "no", "on", "off", "y", "n":
		return false
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		isSafePunct := c == '.' || c == '_' || c == '/' || c == '-'
		if !isAlphaNum && !isSafePunct {
			return false
		}
		if i == 0 && c == '-' {
			return false
		}
	}
	return true
}
