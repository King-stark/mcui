package singbox

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestSOCKSInbound(t *testing.T) {
	ib := proto.InboundSpec{Tag: "test", Protocol: proto.ProtocolSOCKS, Port: 1080}
	render := func(users ...proto.InboundUserSpec) []byte {
		t.Helper()
		ib.Users = users
		raw, _, err := RenderConfig(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{ib}}, RenderOptions{})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var cfg FullConfig
	if err := json.Unmarshal(render(), &cfg); err != nil || len(cfg.Inbounds) != 0 {
		t.Fatal("empty SOCKS inbound would allow anonymous access", err)
	}
	a := proto.InboundUserSpec{Email: "alice", Password: "secret"}
	b := proto.InboundUserSpec{Email: "bob", Password: "second"}
	old := render(a, b)
	if err := json.Unmarshal(old, &cfg); err != nil || len(cfg.Inbounds) != 1 {
		t.Fatal("missing SOCKS inbound", err)
	}
	in := cfg.Inbounds[0]
	users := in["users"].([]any)
	if in["type"] != "socks" || in["tls"] != nil || len(users) != 2 ||
		users[0].(map[string]any)["username"] != a.Email || users[0].(map[string]any)["password"] != a.Password {
		t.Fatalf("unexpected SOCKS config: %v", in)
	}
	if safeCredentialRollback(old, render(b)) || safeCredentialRollback(old, render()) {
		t.Fatal("rollback must not restore revoked SOCKS accounts")
	}
}

func TestRenderConfigProtocolsAndAPIs(t *testing.T) {
	keys, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	certDir := t.TempDir()

	hy2Settings, _ := json.Marshal(map[string]any{
		"upMbps":                100,
		"downMbps":              200,
		"obfsType":              "salamander",
		"obfsPassword":          "obfs-secret",
		"ignoreClientBandwidth": true,
	})
	hy2Stream, _ := json.Marshal(map[string]any{
		"network":     "udp",
		"security":    "tls",
		"tlsSettings": map[string]any{"serverName": "hy2.example.com", "selfSigned": true},
	})

	tuicSettings, _ := json.Marshal(map[string]any{
		"congestionControl": "bbr",
		"zeroRttHandshake":  true,
		"heartbeat":         "10s",
	})
	tuicStream, _ := json.Marshal(map[string]any{
		"network":     "udp",
		"security":    "tls",
		"tlsSettings": map[string]any{"serverName": "tuic.example.com", "selfSigned": true},
	})

	anytlsSettings, _ := json.Marshal(map[string]any{
		"paddingScheme": []string{"stop=8", "0=30-30"},
	})
	anytlsStream, _ := json.Marshal(map[string]any{
		"network":     "tcp",
		"security":    "tls",
		"tlsSettings": map[string]any{"serverName": "any.example.com", "selfSigned": true},
	})

	vlessStream, _ := json.Marshal(map[string]any{
		"network":  "tcp",
		"security": "reality",
		"realitySettings": map[string]any{
			"dest":        "www.microsoft.com:443",
			"serverNames": []string{"www.microsoft.com"},
			"privateKey":  keys.PrivateKey,
			"shortIds":    []string{"01234567"},
		},
	})

	ssKey, err := crypto.RandomBase64(16)
	if err != nil {
		t.Fatal(err)
	}
	ssSettings, _ := json.Marshal(map[string]any{
		"method":   "2022-blake3-aes-128-gcm",
		"password": ssKey,
	})
	ssShadowtlsStream, _ := json.Marshal(map[string]any{
		"network":  "tcp",
		"security": "shadowtls",
		"shadowtlsSettings": map[string]any{
			"version":         3,
			"handshakeServer": "gateway.icloud.com",
			"handshakePort":   443,
			"strictMode":      true,
		},
	})

	certFile := filepath.Join(certDir, "c.pem")
	keyFile := filepath.Join(certDir, "k.pem")

	trojanStream, _ := json.Marshal(map[string]any{
		"network":     "ws",
		"security":    "tls",
		"wsSettings":  map[string]any{"path": "/trojan", "headers": map[string]any{"Host": "cdn.example.com"}},
		"tlsSettings": map[string]any{"serverName": "cdn.example.com", "certificates": []map[string]any{{"certificateFile": certFile, "keyFile": keyFile}}},
	})

	vmessStream, _ := json.Marshal(map[string]any{
		"network":             "httpupgrade",
		"security":            "tls",
		"httpupgradeSettings": map[string]any{"path": "/hu", "host": "hu.example.com"},
		"tlsSettings":         map[string]any{"serverName": "hu.example.com", "certificates": []map[string]any{{"certificateFile": certFile, "keyFile": keyFile}}},
	})

	naiveStream, _ := json.Marshal(map[string]any{
		"network":     "tcp",
		"security":    "tls",
		"tlsSettings": map[string]any{"serverName": "naive.example.com", "certificates": []map[string]any{{"certificateFile": certFile, "keyFile": keyFile}}},
	})

	users := []proto.InboundUserSpec{{
		Email:    "alice@example.com",
		UUID:     "01234567-89ab-cdef-0123-456789abcdef",
		Password: "alice-password",
		Flow:     "xtls-rprx-vision",
	}}

	spec := proto.DesiredCoreSpec{
		CoreType: proto.CoreSingbox,
		Inbounds: []proto.InboundSpec{
			{Tag: "hy2-1", Protocol: proto.ProtocolHysteria2, Listen: "::", Port: 10001, Settings: hy2Settings, StreamSettings: hy2Stream, Users: users},
			{Tag: "tuic-1", Protocol: proto.ProtocolTUIC, Listen: "::", Port: 10002, Settings: tuicSettings, StreamSettings: tuicStream, Users: users},
			{Tag: "anytls-1", Protocol: proto.ProtocolAnyTLS, Listen: "::", Port: 10003, Settings: anytlsSettings, StreamSettings: anytlsStream, Users: users},
			{Tag: "vless-1", Protocol: proto.ProtocolVLESS, Listen: "::", Port: 10004, StreamSettings: vlessStream, Users: users},
			{Tag: "ss-st-1", Protocol: proto.ProtocolShadowsocks, Listen: "::", Port: 10005, Settings: ssSettings, StreamSettings: ssShadowtlsStream, Users: users},
			{Tag: "trojan-1", Protocol: proto.ProtocolTrojan, Listen: "::", Port: 10006, StreamSettings: trojanStream, Users: users},
			{Tag: "vmess-1", Protocol: proto.ProtocolVMess, Listen: "::", Port: 10007, StreamSettings: vmessStream, Users: users},
			{Tag: "naive-1", Protocol: proto.ProtocolNaive, Listen: "::", Port: 10008, StreamSettings: naiveStream, Users: users},
		},
	}

	raw, hash, err := RenderConfig(spec, RenderOptions{
		APIPort:     19090,
		UseV2RayAPI: true,
		CertDir:     certDir,
	})
	if err != nil {
		t.Fatalf("RenderConfig failed: %v", err)
	}
	if hash == "" {
		t.Fatal("expected non-empty config hash")
	}

	var parsed FullConfig
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid rendered JSON: %v", err)
	}
	// 8 specs -> 9 rendered inbounds (ss-st-1 emits ss-st-1-ss + ss-st-1)
	if len(parsed.Inbounds) != 9 {
		t.Fatalf("rendered inbound count = %d, want 9", len(parsed.Inbounds))
	}

	// Self-signed certs should exist on disk
	if _, err := os.Stat(filepath.Join(certDir, "hy2-1.crt")); err != nil {
		t.Fatalf("missing self-signed cert: %v", err)
	}

	v2rayAPI, ok := parsed.Experimental["v2ray_api"].(map[string]any)
	if !ok {
		t.Fatalf("missing v2ray_api block in %v", parsed.Experimental)
	}
	if v2rayAPI["listen"] != "127.0.0.1:19090" {
		t.Fatalf("unexpected v2ray_api listen: %v", v2rayAPI["listen"])
	}

	// Verify clash_api fallback rendering and stable hash
	rawClash, hashClash, err := RenderConfig(spec, RenderOptions{
		APIPort:     19091,
		UseClashAPI: true,
		ClashSecret: "secret-123",
		CertDir:     certDir,
	})
	if err != nil {
		t.Fatalf("RenderConfig clash failed: %v", err)
	}
	if hashClash == hash {
		t.Fatal("expected different hash for clash_api vs v2ray_api")
	}
	if !strings.Contains(string(rawClash), `"clash_api"`) || strings.Contains(string(rawClash), `"v2ray_api"`) {
		t.Fatalf("unexpected experimental block: %s", string(rawClash))
	}
}

func TestRenderConfigIncludesEndpointsAndSeparateRuleSets(t *testing.T) {
	raw, _, err := RenderConfig(proto.DesiredCoreSpec{
		CoreType:  proto.CoreSingbox,
		Outbounds: json.RawMessage(`[{"type":"direct","tag":"direct"}]`),
		Endpoints: json.RawMessage(`[{"type":"wireguard","tag":"warp","address":["172.16.0.2/32"],"private_key":"key","peers":[]}]`),
		Routing:   json.RawMessage(`{"rules":[{"rule_set":"blocklist","action":"reject"}],"final":"direct"}`),
		DNS:       json.RawMessage(`{"servers":[{"type":"local","tag":"local"}],"final":"local"}`),
		RuleSet:   json.RawMessage(`[{"type":"remote","tag":"blocklist","format":"binary","url":"https://example.org/blocklist.srs"}]`),
	}, RenderOptions{})
	if err != nil {
		t.Fatalf("RenderConfig failed: %v", err)
	}
	var config FullConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatal(err)
	}
	if len(config.Endpoints) != 1 || config.Endpoints[0]["tag"] != "warp" {
		t.Fatalf("endpoints = %#v, want the configured WireGuard endpoint", config.Endpoints)
	}
	ruleSets, ok := config.Route["rule_set"].([]any)
	if !ok || len(ruleSets) != 1 {
		t.Fatalf("route.rule_set = %#v, want one configured rule set", config.Route["rule_set"])
	}
}

func TestRenderConfigResolvesManagedCertificate(t *testing.T) {
	root := t.TempDir()
	id := "b14e85ef-70b6-42ec-89ab-a96ee7366542"
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"fullchain.pem", "privkey.pem"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("test"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	spec := proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{{
		Tag: "hy2", Protocol: proto.ProtocolHysteria2, Port: 443,
		StreamSettings: json.RawMessage(`{"network":"udp","security":"tls","tlsSettings":{"managedCertificateId":"b14e85ef-70b6-42ec-89ab-a96ee7366542"}}`),
	}}}
	raw, _, err := RenderConfig(spec, RenderOptions{ManagedCertDir: root})
	if err != nil {
		t.Fatalf("RenderConfig: %v", err)
	}
	if !strings.Contains(string(raw), id) || !strings.Contains(string(raw), "fullchain.pem") || !strings.Contains(string(raw), "privkey.pem") {
		t.Fatalf("managed certificate paths not rendered: %s", raw)
	}
}

func TestSkipEmptySingleUserSS2022AndShadowTLS(t *testing.T) {
	spec := proto.DesiredCoreSpec{
		CoreType: proto.CoreSingbox,
		Inbounds: []proto.InboundSpec{
			{
				Tag:      "ss-chacha",
				Protocol: proto.ProtocolShadowsocks,
				Port:     8388,
				Settings: json.RawMessage(`{"method":"2022-blake3-chacha20-poly1305","password":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}`),
			},
			{
				Tag:            "ss-st",
				Protocol:       proto.ProtocolShadowsocks,
				Port:           8389,
				Settings:       json.RawMessage(`{"method":"2022-blake3-aes-128-gcm","password":"AAAAAAAAAAAAAAAAAAAAAA=="}`),
				StreamSettings: json.RawMessage(`{"network":"tcp","security":"shadowtls"}`),
			},
		},
	}
	raw, _, err := RenderConfig(spec, RenderOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var cfg FullConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Inbounds) != 0 {
		t.Fatalf("expected empty inbounds skipped, got %d", len(cfg.Inbounds))
	}
}

func TestParseQueryStatsResponseAndClashTracker(t *testing.T) {
	encodeString := func(fieldNum int, s string) []byte {
		out := []byte{byte((fieldNum << 3) | 2)}
		out = binary.AppendUvarint(out, uint64(len(s)))
		return append(out, s...)
	}
	encodeVarint := func(fieldNum int, v uint64) []byte {
		out := []byte{byte((fieldNum << 3) | 0)}
		return binary.AppendUvarint(out, v)
	}
	makeStat := func(name string, val uint64) []byte {
		msg := append(encodeString(1, name), encodeVarint(2, val)...)
		out := []byte{(1 << 3) | 2}
		out = binary.AppendUvarint(out, uint64(len(msg)))
		return append(out, msg...)
	}

	var payload []byte
	payload = append(payload, makeStat("user>>>alice@example.com>>>traffic>>>uplink", 120)...)
	payload = append(payload, makeStat("user>>>alice@example.com>>>traffic>>>downlink", 340)...)
	payload = append(payload, makeStat("inbound>>>ss-1-ss>>>traffic>>>uplink", 500)...)
	payload = append(payload, makeStat("inbound>>>ss-1-ss>>>traffic>>>downlink", 900)...)

	users, inbounds, err := parseQueryStatsResponse(payload)
	if err != nil {
		t.Fatal(err)
	}
	if users["alice@example.com"].Up != 120 || users["alice@example.com"].Down != 340 {
		t.Fatalf("unexpected user stats: %+v", users)
	}
	if inbounds["ss-1"].Up != 500 || inbounds["ss-1"].Down != 900 {
		t.Fatalf("unexpected normalized inbound stats: %+v", inbounds)
	}

	tracker := newClashTrafficTracker()
	var snap1 clashConnectionsSnapshot
	_ = json.Unmarshal([]byte(`{"connections":[{"id":"c1","upload":100,"download":250,"metadata":{"type":"hysteria2/hy2-1"}}]}`), &snap1)
	tracker.ingestSnapshot(snap1)
	d1 := tracker.drain()
	if d1["hy2-1"].Up != 100 || d1["hy2-1"].Down != 250 {
		t.Fatalf("first delta mismatch: %+v", d1)
	}

	var snap2 clashConnectionsSnapshot
	_ = json.Unmarshal([]byte(`{"connections":[{"id":"c1","upload":180,"download":400,"metadata":{"type":"hysteria2/hy2-1"}}]}`), &snap2)
	tracker.ingestSnapshot(snap2)
	d2 := tracker.drain()
	if d2["hy2-1"].Up != 80 || d2["hy2-1"].Down != 150 {
		t.Fatalf("second delta mismatch: %+v", d2)
	}
}
