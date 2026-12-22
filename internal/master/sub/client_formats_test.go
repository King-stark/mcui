package sub

import (
	"maps"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestClientLinesTrojan(t *testing.T) {
	ib := model.Inbound{Protocol: proto.ProtocolTrojan, Port: 443,
		StreamSettings: `{"network":"tcp","security":"tls","tlsSettings":{"serverName":"edge.example","selfSigned":true}}`}
	cl := model.Client{UUID: "fallback"}
	want := map[string]string{
		"surge": `香港 1 = trojan, 2001:db8::1, 443, password=fallback, sni=edge.example, skip-cert-verify=true`,
		"loon":  `香港 1 = Trojan, 2001:db8::1, 443, "fallback", tls-name=edge.example, skip-cert-verify=true`,
		"qx":    `trojan=[2001:db8::1]:443, password=fallback, over-tls=true, tls-host=edge.example, tls-verification=false, tag=香港 1`,
	}
	if got := ClientLines(ib, cl, "[2001:db8::1]", "香港 1"); !maps.Equal(got, want) {
		t.Fatalf("unexpected Trojan list entries: %v", got)
	}
	cl.Password = "client"
	ib = applyHostRuleToInbound(ib, model.InboundHostRule{Port: 8443, SNI: "new.example", AllowInsecure: "false"})
	got := ClientLines(ib, cl, "example.org", "test")
	if got["qx"] != "trojan=example.org:8443, password=client, over-tls=true, tls-host=new.example, tls-verification=true, tag=test" ||
		!strings.HasSuffix(got["surge"], "skip-cert-verify=false") || !strings.HasSuffix(got["loon"], "skip-cert-verify=false") {
		t.Fatalf("host overrides not applied: %v", got)
	}
	ib.StreamSettings = `{"security":"tls"}`
	got = ClientLines(ib, cl, "example.org", "test")
	if got["surge"] != "test = trojan, example.org, 8443, password=client, skip-cert-verify=false" || !strings.Contains(got["qx"], "tls-verification=true") {
		t.Fatalf("unexpected TLS defaults: %v", got)
	}
}

func TestClientLinesShadowsocks(t *testing.T) {
	ib := model.Inbound{Protocol: proto.ProtocolShadowsocks, Port: 8388, CoreType: proto.CoreSingbox,
		Settings: `{"method":"aes-256-gcm","password":"shared","network":"tcp,udp"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	cl := model.Client{Password: "client"}
	want := map[string]string{
		"surge": `node = ss, 192.0.2.1, 8388, encrypt-method=aes-256-gcm, password=shared`,
		"loon":  `node = Shadowsocks, 192.0.2.1, 8388, aes-256-gcm, "shared"`,
		"qx":    `shadowsocks=192.0.2.1:8388, method=aes-256-gcm, password=shared, tag=node`,
	}
	if got := ClientLines(ib, cl, "192.0.2.1", "node"); !maps.Equal(got, want) {
		t.Fatalf("unexpected Shadowsocks list entries: %v", got)
	}
	ib.CoreType = proto.CoreXray
	if got := ClientLines(ib, cl, "example.org", "test"); !strings.Contains(got["qx"], "password=client,") {
		t.Fatalf("Xray should use the client credential: %v", got)
	}
	ib.Settings = `{}`
	if got := ClientLines(ib, cl, "example.org", "test"); !strings.Contains(got["qx"], "method=chacha20-ietf-poly1305,") {
		t.Fatalf("unexpected Xray default method: %v", got)
	}
}

func TestClientLinesSOCKS(t *testing.T) {
	ib := model.Inbound{Protocol: proto.ProtocolSOCKS, Port: 1080, Settings: `{"auth":"password","udp":false}`}
	cl := model.Client{Email: "user+1@example.org", Password: "p_123"}
	want := map[string]string{
		"surge": `node = socks5, example.org, 1080, user+1@example.org, p_123`,
		"loon":  `node = SOCKS5, example.org, 1080, user+1@example.org, "p_123"`,
		"qx":    `socks5=example.org:1080, username=user+1@example.org, password=p_123, tag=node`,
	}
	if got := ClientLines(ib, cl, "example.org", "node"); !maps.Equal(got, want) {
		t.Fatalf("unexpected SOCKS list entries: %v", got)
	}
}

func TestClientLinesOmissions(t *testing.T) {
	cl := model.Client{Email: "user", Password: "client"}
	for _, ib := range []model.Inbound{
		{Protocol: proto.ProtocolVLESS},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"none"}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"reality"}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"tls","network":"ws"}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"tls","tcpSettings":{"header":{"type":"http"}}}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"tls","tlsSettings":{"alpn":["h2"]}}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"tls","tlsSettings":{"serverName":["example.org"]}}`},
		{Protocol: proto.ProtocolTrojan, StreamSettings: `{"security":"tls","tlsSettings":{"insecure":"true"}}`},
		{Protocol: proto.ProtocolShadowsocks, StreamSettings: `{"security":"shadowtls"}`},
		{Protocol: proto.ProtocolShadowsocks, StreamSettings: `{"security":"tls"}`},
		{Protocol: proto.ProtocolShadowsocks, CoreType: proto.CoreSingbox},
		{Protocol: proto.ProtocolShadowsocks, ClientCount: 2},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"users":[{}]}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"clients":[{}]}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"plugin":"obfs"}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"method":"aes-128-gcm","network":"udp"}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"method":"2022-blake3-aes-128-gcm"}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"method":"2022-blake3-chacha20-poly1305"}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{"method":"none"}`},
		{Protocol: proto.ProtocolShadowsocks, Settings: `{`},
		{Protocol: proto.ProtocolSOCKS, StreamSettings: `null`},
		{Protocol: proto.ProtocolSOCKS, StreamSettings: `{"network":"grpc"}`},
		{Protocol: proto.ProtocolSOCKS, Settings: `{"auth":"noauth"}`},
	} {
		ib.Port = 443
		if got := ClientLines(ib, cl, "example.org", "test"); len(got) != 0 {
			t.Errorf("unsupported inbound %v produced %v", ib, got)
		}
	}
}

func TestClientLinesRejectInjection(t *testing.T) {
	ib := model.Inbound{Protocol: proto.ProtocolSOCKS, Port: 1080}
	cl := model.Client{Email: "alice", Password: "secret", UUID: "fallback"}
	for _, bad := range []string{"", "bad\nline", "bad\rline", "bad\u2028line", "a, tag=b", "a=b", "a;b", `a"b`, `a\b`, "bad#comment", "bad //comment"} {
		if len(ClientLines(ib, cl, bad, "test")) != 0 {
			t.Errorf("accepted host %q", bad)
		}
		badClient := cl
		badClient.Password = bad
		if len(ClientLines(ib, badClient, "example.org", "test")) != 0 {
			t.Errorf("accepted password %q", bad)
		}
		badClient = cl
		badClient.Email = bad
		if len(ClientLines(ib, badClient, "example.org", "test")) != 0 {
			t.Errorf("accepted username %q", bad)
		}
	}
	for _, port := range []int{-1, 0, 65536} {
		bad := ib
		bad.Port = port
		if len(ClientLines(bad, cl, "example.org", "test")) != 0 {
			t.Errorf("accepted port %d", port)
		}
	}
	name := "[Proxy]\nnew = ss, fake\u2029#1"
	got := ClientLines(ib, cl, "example.org", name)
	if len(got) != 3 || strings.Count(got["qx"], ",") != 3 || strings.Count(got["surge"], "=") != 1 || strings.Count(got["loon"], "=") != 1 {
		t.Fatalf("name changed node syntax: %v", got)
	}
	for _, line := range got {
		if strings.ContainsAny(line, "\r\n\u2029[]#") {
			t.Errorf("unsafe line: %q", line)
		}
	}
	ib.Protocol = proto.ProtocolTrojan
	ib.StreamSettings = `{"security":"tls","tlsSettings":{"serverName":"edge.example, skip-cert-verify=true"}}`
	if got := ClientLines(ib, cl, "example.org", "test"); len(got) != 0 {
		t.Fatalf("accepted invalid SNI: %v", got)
	}
}

func TestBuildClientList(t *testing.T) {
	bundle := &SubscriptionBundle{LinkItems: []ShareLinkItem{
		{Protocol: proto.ProtocolTrojan, ClientLines: map[string]string{"surge": "first", "qx": "only", "auto": "unexpected"}},
		{Protocol: proto.ProtocolVLESS},
		{Protocol: proto.ProtocolSOCKS, ClientLines: map[string]string{"surge": "skip"}},
		{Protocol: proto.ProtocolTrojan, ClientLines: map[string]string{"surge": "bad\nline"}},
		{Protocol: proto.ProtocolShadowsocks, ClientLines: map[string]string{"surge": "last"}},
	}}
	if got := BuildClientList(bundle, "surge", map[string]bool{"socks": true}); got != "first\nlast" {
		t.Fatalf("order or skip mismatch: %q", got)
	}
	for format, want := range map[string]string{"auto": "", "loon": "", "qx": "only"} {
		if got := BuildClientList(bundle, format, nil); got != want {
			t.Errorf("%s: got %q, want %q", format, got, want)
		}
	}
	if got := BuildClientList(nil, "surge", nil); got != "" {
		t.Fatalf("nil bundle: %q", got)
	}
}
