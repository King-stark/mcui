package sub

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
)

func buildSingboxOutbounds(ib model.Inbound, cl model.Client, host, flow, remark string) []map[string]any {
	server := strings.Trim(strings.TrimSpace(host), "[]")
	if server == "" {
		return nil
	}

	var stream map[string]any
	_ = json.Unmarshal([]byte(ib.StreamSettings), &stream)
	var settings map[string]any
	_ = json.Unmarshal([]byte(ib.Settings), &settings)

	network := strings.ToLower(strField(stream, "network", "tcp"))
	security := strings.ToLower(strField(stream, "security", "none"))
	pwd := cl.Password
	if pwd == "" {
		pwd = cl.UUID
	}

	switch ib.Protocol {
	case proto.ProtocolHysteria2:
		ob := map[string]any{
			"type":        "hysteria2",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"password":    pwd,
			"tls":         singboxClientTLS(stream, true, []string{"h3"}),
		}
		if up := intField(settings, "upMbps", "up_mbps"); up > 0 {
			ob["up_mbps"] = up
		}
		if down := intField(settings, "downMbps", "down_mbps"); down > 0 {
			ob["down_mbps"] = down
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
			ob["obfs"] = map[string]any{"type": obfsType, "password": obfsPwd}
		}
		return []map[string]any{ob}

	case proto.ProtocolTUIC:
		ob := map[string]any{
			"type":               "tuic",
			"tag":                remark,
			"server":             server,
			"server_port":        ib.Port,
			"uuid":               cl.UUID,
			"password":           pwd,
			"congestion_control": strField(settings, "congestionControl", strField(settings, "congestion_control", "bbr")),
			"udp_relay_mode":     strField(settings, "udpRelayMode", strField(settings, "udp_relay_mode", "native")),
			"tls":                singboxClientTLS(stream, true, []string{"h3"}),
		}
		if boolField(settings, "zeroRttHandshake", "zero_rtt_handshake") {
			ob["zero_rtt_handshake"] = true
		}
		return []map[string]any{ob}

	case proto.ProtocolAnyTLS:
		return []map[string]any{{
			"type":        "anytls",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"password":    pwd,
			"tls":         singboxClientTLS(stream, true, nil),
		}}

	case proto.ProtocolSOCKS:
		ob := map[string]any{
			"type":        "socks",
			"version":     "5",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"username":    cl.Email,
			"password":    cl.Password,
		}
		if ib.CoreType != proto.CoreSingbox && !boolField(settings, "udp") {
			ob["network"] = "tcp"
		}
		return []map[string]any{ob}

	case proto.ProtocolNaive:
		return []map[string]any{{
			"type":        "naive",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"username":    cl.Email,
			"password":    pwd,
			"tls":         singboxClientTLS(stream, true, nil),
		}}

	case proto.ProtocolVLESS:
		if network == "xhttp" {
			return nil
		}
		ob := map[string]any{
			"type":        "vless",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"uuid":        cl.UUID,
		}
		if flow != "" && (network == "" || network == "tcp") {
			ob["flow"] = flow
		}
		if tr := singboxClientTransport(network, stream); tr != nil {
			ob["transport"] = tr
		}
		if tlsObj := singboxClientTLSBySecurity(security, stream); tlsObj != nil {
			ob["tls"] = tlsObj
		}
		return []map[string]any{ob}

	case proto.ProtocolTrojan:
		if network == "xhttp" {
			return nil
		}
		ob := map[string]any{
			"type":        "trojan",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"password":    pwd,
		}
		if tr := singboxClientTransport(network, stream); tr != nil {
			ob["transport"] = tr
		}
		if tlsObj := singboxClientTLSBySecurity(security, stream); tlsObj != nil {
			ob["tls"] = tlsObj
		}
		return []map[string]any{ob}

	case proto.ProtocolVMess:
		if network == "xhttp" || security == "reality" {
			return nil
		}
		ob := map[string]any{
			"type":        "vmess",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"uuid":        cl.UUID,
			"security":    "auto",
			"alter_id":    0,
		}
		if tr := singboxClientTransport(network, stream); tr != nil {
			ob["transport"] = tr
		}
		if tlsObj := singboxClientTLSBySecurity(security, stream); tlsObj != nil {
			ob["tls"] = tlsObj
		}
		return []map[string]any{ob}

	case proto.ProtocolShadowsocks:
		method := strField(settings, "method", "chacha20-ietf-poly1305")
		ssPwd := pwd
		if strings.HasPrefix(method, "2022-blake3-") {
			serverKey := strField(settings, "password", "")
			if serverKey == "" {
				return nil
			}
			if method == "2022-blake3-chacha20-poly1305" {
				ssPwd = serverKey
			} else {
				ssPwd = serverKey + ":" + crypto.Shadowsocks2022UserKey(method, pwd)
			}
		} else if serverPwd := strField(settings, "password", ""); serverPwd != "" && ib.CoreType == proto.CoreSingbox {
			ssPwd = serverPwd
		}
		if security == "shadowtls" {
			stMap := shadowtlsMap(settings, stream)
			stHost := strField(stMap, "handshakeServer", strField(stMap, "server", "gateway.icloud.com"))
			detourTag := remark + " (ShadowTLS)"
			stOb := map[string]any{
				"type":        "shadowtls",
				"tag":         detourTag,
				"server":      server,
				"server_port": ib.Port,
				"version":     3,
				"password":    pwd,
				"tls": map[string]any{
					"enabled":     true,
					"server_name": stHost,
				},
			}
			ssOb := map[string]any{
				"type":     "shadowsocks",
				"tag":      remark,
				"method":   method,
				"password": ssPwd,
				"detour":   detourTag,
			}
			return []map[string]any{ssOb, stOb}
		}
		return []map[string]any{{
			"type":        "shadowsocks",
			"tag":         remark,
			"server":      server,
			"server_port": ib.Port,
			"method":      method,
			"password":    ssPwd,
		}}
	}
	return nil
}

func singboxClientTLS(stream map[string]any, enabled bool, defaultALPN []string) map[string]any {
	tlsObj := map[string]any{"enabled": enabled}
	if sni := tlsSNI(stream); sni != "" {
		tlsObj["server_name"] = sni
	}
	if tlsInsecure(stream) {
		tlsObj["insecure"] = true
	}
	if alpn := tlsFirstALPN(stream); alpn != "" {
		tlsObj["alpn"] = []string{alpn}
	} else if len(defaultALPN) > 0 {
		tlsObj["alpn"] = defaultALPN
	}
	if tlsMap, ok := stream["tlsSettings"].(map[string]any); ok {
		if fp := strField(tlsMap, "fingerprint", ""); fp != "" {
			tlsObj["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		}
	}
	return tlsObj
}

func singboxClientTLSBySecurity(security string, stream map[string]any) map[string]any {
	switch security {
	case "tls":
		return singboxClientTLS(stream, true, nil)
	case "reality":
		rMap, _ := stream["realitySettings"].(map[string]any)
		if rMap == nil {
			return nil
		}
		sni := strField(rMap, "serverName", "")
		if sni == "" {
			if names, ok := rMap["serverNames"].([]any); ok && len(names) > 0 {
				if first, ok := names[0].(string); ok {
					sni = first
				}
			}
		}
		sid := strField(rMap, "shortId", "")
		if sid == "" {
			if sids, ok := rMap["shortIds"].([]any); ok && len(sids) > 0 {
				if first, ok := sids[0].(string); ok {
					sid = first
				}
			}
		}
		fp := strField(rMap, "fingerprint", "chrome")
		return map[string]any{
			"enabled":     true,
			"server_name": sni,
			"utls": map[string]any{
				"enabled":     true,
				"fingerprint": fp,
			},
			"reality": map[string]any{
				"enabled":    true,
				"public_key": strField(rMap, "publicKey", ""),
				"short_id":   sid,
			},
		}
	default:
		return nil
	}
}

func singboxClientTransport(network string, stream map[string]any) map[string]any {
	switch network {
	case "ws":
		wsMap, _ := stream["wsSettings"].(map[string]any)
		tr := map[string]any{
			"type": "ws",
			"path": strField(wsMap, "path", "/"),
		}
		headers := make(map[string]any)
		if h := strField(wsMap, "host", ""); h != "" {
			headers["Host"] = h
		} else if hdrs, ok := wsMap["headers"].(map[string]any); ok {
			if hh := strField(hdrs, "Host", ""); hh != "" {
				headers["Host"] = hh
			}
		}
		if len(headers) > 0 {
			tr["headers"] = headers
		}
		return tr
	case "grpc":
		gMap, _ := stream["grpcSettings"].(map[string]any)
		return map[string]any{
			"type":         "grpc",
			"service_name": strField(gMap, "serviceName", "grpc"),
		}
	case "httpupgrade":
		huMap, _ := stream["httpupgradeSettings"].(map[string]any)
		tr := map[string]any{
			"type": "httpupgrade",
			"path": strField(huMap, "path", "/"),
		}
		if h := strField(huMap, "host", ""); h != "" {
			tr["host"] = h
		}
		return tr
	default:
		return nil
	}
}

// BuildSingboxConfig renders a sing-box >= 1.12.0 client JSON template from a SubscriptionBundle.
func BuildSingboxConfig(bundle *SubscriptionBundle, skipProtocols map[string]bool) ([]byte, error) {
	referencedDetours := make(map[string]bool)
	for _, ob := range bundle.SingboxItems {
		typ, _ := ob["type"].(string)
		if typ == "shadowtls" || skipProtocols[strings.ToLower(typ)] {
			continue
		}
		if detour, _ := ob["detour"].(string); detour != "" {
			referencedDetours[detour] = true
		}
	}

	nodeTags := make([]string, 0, len(bundle.SingboxItems))
	nodeOutbounds := make([]map[string]any, 0, len(bundle.SingboxItems))
	for _, ob := range bundle.SingboxItems {
		typ, _ := ob["type"].(string)
		tag, _ := ob["tag"].(string)
		if typ == "shadowtls" {
			if skipProtocols["shadowtls"] || !referencedDetours[tag] {
				continue
			}
			nodeOutbounds = append(nodeOutbounds, ob)
			continue
		}
		if skipProtocols[strings.ToLower(typ)] {
			continue
		}
		if tag != "" {
			nodeTags = append(nodeTags, tag)
		}
		nodeOutbounds = append(nodeOutbounds, ob)
	}

	selectorOutbounds := make([]string, 0, len(nodeTags)+2)
	if len(nodeTags) > 0 {
		selectorOutbounds = append(selectorOutbounds, "auto")
		selectorOutbounds = append(selectorOutbounds, nodeTags...)
	}
	selectorOutbounds = append(selectorOutbounds, "direct")

	tpl := renderTemplate(bundle.Template, "singbox", nodeTags)
	outbounds := make([]map[string]any, 0, len(nodeOutbounds)+3)
	outbounds = append(outbounds, map[string]any{
		"type":      "selector",
		"tag":       tpl.GroupName,
		"outbounds": selectorOutbounds,
	})
	if len(nodeTags) > 0 {
		interval := strconv.Itoa(tpl.IntervalSeconds) + "s"
		if tpl.IntervalSeconds%60 == 0 {
			interval = strconv.Itoa(tpl.IntervalSeconds/60) + "m"
		}
		outbounds = append(outbounds, map[string]any{
			"type":      "urltest",
			"tag":       "auto",
			"outbounds": nodeTags,
			"url":       tpl.TestURL,
			"interval":  interval,
		})
	}
	outbounds = append(outbounds, nodeOutbounds...)
	outbounds = append(outbounds, map[string]any{
		"type": "direct",
		"tag":  "direct",
	})

	cfg := map[string]any{
		"log": map[string]any{"level": "info"},
		"inbounds": []map[string]any{
			{
				"type":        "mixed",
				"tag":         "mixed-in",
				"listen":      "127.0.0.1",
				"listen_port": tpl.MixedPort,
			},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []map[string]any{
				{"action": "sniff"},
				{"ip_is_private": true, "outbound": "direct"},
			},
			"final": tpl.GroupName,
		},
	}
	return json.MarshalIndent(cfg, "", "  ")
}
