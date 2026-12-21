package xray

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestSOCKSInbound(t *testing.T) {
	ib := proto.InboundSpec{Tag: "test", Protocol: proto.ProtocolSOCKS, Port: 1080,
		Settings: json.RawMessage(`{"udp":true,"auth":"noauth","accounts":[{"user":"other"}]}`)}
	render := func(users ...proto.InboundUserSpec) []byte {
		t.Helper()
		ib.Users = users
		raw, _, err := RenderConfig(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{ib}}, 12345)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var cfg FullConfig
	if err := json.Unmarshal(render(), &cfg); err != nil || len(cfg.Inbounds) != 1 {
		t.Fatal("empty SOCKS inbound must leave only the API listener", err)
	}
	a := proto.InboundUserSpec{Email: "alice", Password: "secret"}
	b := proto.InboundUserSpec{Email: "bob", Password: "second"}
	old := render(a, b)
	if err := json.Unmarshal(old, &cfg); err != nil || len(cfg.Inbounds) != 2 {
		t.Fatal("missing SOCKS inbound", err)
	}
	in := cfg.Inbounds[1]
	s := in["settings"].(map[string]any)
	accounts := s["accounts"].([]any)
	if in["protocol"] != "socks" || s["auth"] != "password" || s["udp"] != true || len(accounts) != 2 ||
		accounts[0].(map[string]any)["user"] != a.Email || accounts[0].(map[string]any)["pass"] != a.Password {
		t.Fatalf("unexpected SOCKS config: %v", in)
	}
	if !safeCredentialRollback(render(a), old) || safeCredentialRollback(old, render(a)) || safeCredentialRollback(old, render()) {
		t.Fatal("rollback must not restore revoked SOCKS accounts")
	}
	b.Password = "changed"
	if safeCredentialRollback(old, render(a, b)) {
		t.Fatal("rollback restored an old password")
	}
}

func TestSS2022Configuration(t *testing.T) {
	for _, method := range []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"} {
		t.Run(method, func(t *testing.T) {
			settings, _ := json.Marshal(map[string]string{"method": method, "password": "server-key"})
			ib := proto.InboundSpec{Protocol: proto.ProtocolShadowsocks, Settings: settings, Users: []proto.InboundUserSpec{{Email: "alice", Password: "client-password"}}}
			entry, err := renderInbound(ib)
			if err != nil {
				t.Fatal(err)
			}
			got := entry["settings"].(map[string]any)
			if method == "2022-blake3-chacha20-poly1305" {
				if _, ok := got["clients"]; ok {
					t.Fatal("ChaCha must use single-user configuration")
				}
				ib.Users = nil
				raw, _, err := RenderConfig(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{ib}}, 12345)
				if err != nil {
					t.Fatal(err)
				}
				var config FullConfig
				if err := json.Unmarshal(raw, &config); err != nil {
					t.Fatal(err)
				}
				if len(config.Inbounds) != 1 {
					t.Fatal("empty ChaCha inbound must not be active")
				}
			} else {
				clients := got["clients"].([]map[string]any)
				if clients[0]["password"] != crypto.Shadowsocks2022UserKey(method, "client-password") {
					t.Fatal("user key does not match subscription key")
				}
				if _, ok := clients[0]["method"]; ok {
					t.Fatal("SS2022 user cannot set method")
				}
			}
		})
	}
}

func TestExtendedProtocolsWithRealXray(t *testing.T) {
	bin := os.Getenv("MCUI_TEST_XRAY_BINARY")
	if bin == "" {
		t.Skip("set MCUI_TEST_XRAY_BINARY to validate with Xray")
	}
	keys, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"vless", "2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"} {
		t.Run(method, func(t *testing.T) {
			ib := proto.InboundSpec{Tag: "test", Port: 12346, Users: []proto.InboundUserSpec{{Email: "test@example.com", UUID: "01234567-89ab-cdef-0123-456789abcdef", Password: "client-password"}}}
			if method == "vless" {
				ib.Protocol = proto.ProtocolVLESS
				ib.Settings, _ = json.Marshal(map[string]string{"decryption": "mlkem768x25519plus.native.600s." + keys.PrivateKey, "encryption": "mlkem768x25519plus.native.0rtt." + keys.PublicKey})
				ib.StreamSettings, _ = json.Marshal(map[string]any{"network": "tcp", "security": "reality", "realitySettings": map[string]any{"show": false, "dest": "www.microsoft.com:443", "serverNames": []string{"www.microsoft.com"}, "privateKey": keys.PrivateKey, "publicKey": keys.PublicKey, "shortIds": []string{"01234567", "abcdef12"}, "maxTimeDiff": 0, "fingerprint": "firefox", "spiderX": "/"}})
			} else {
				ib.Protocol = proto.ProtocolShadowsocks
				n := 32
				if method == "2022-blake3-aes-128-gcm" {
					n = 16
				}
				key, err := crypto.RandomBase64(n)
				if err != nil {
					t.Fatal(err)
				}
				ib.Settings, _ = json.Marshal(map[string]string{"method": method, "password": key})
			}
			raw, _, err := RenderConfig(proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{ib}}, 12345)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "run", "-test", "-config", path)
			cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+filepath.Dir(bin))
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("Xray rejected configuration: %v\n%s", err, output)
			}
		})
	}
}
