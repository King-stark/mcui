package server

import (
	"encoding/json"
	"net"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestDockerNetworkDetection(t *testing.T) {
	t.Setenv("DOCKER_CONTAINER", "false")
	if DockerNetworkFromEnv() != nil {
		t.Fatal("Docker support enabled outside Docker")
	}
	t.Setenv("DOCKER_CONTAINER", "true")
	if DockerNetworkFromEnv() == nil {
		t.Fatal("Docker mode must remain available even when detection fails")
	}

	const noDefault = `Iface Destination Gateway Flags RefCnt Use Metric Mask
eth0 00000000 010011AC 0001 0 0 0 00000000
eth1 00000000 010012AC 0002 0 0 0 00000000
eth2 00000000 00000000 0003 0 0 0 00000000
eth3 00000000 bad-ip   0003 0 0 0 00000000
eth4 00000000 010013AC 0003 0 0 0 00000080
`
	if _, gw := defaultIPv4Route(noDefault); gw.IsValid() {
		t.Fatalf("unexpected gateway %s", gw)
	}
	iface, gw := defaultIPv4Route(noDefault + `eth0 00000000 010011AC 0003 0 0 40 00000000
eth1 00000000 FE0412AC 0003 0 0 10 00000000
eth2 00000000 010013AC 0003 0 0 20 00000000`)
	if iface != "eth1" || gw.String() != "172.18.4.254" {
		t.Fatalf("unexpected route via %s on %s", gw, iface)
	}
	addrs := []net.Addr{&net.IPNet{IP: net.IPv4(172, 18, 5, 3), Mask: net.CIDRMask(24, 32)}}
	if _, err := dockerNetworkForGateway(gw, addrs); err == nil {
		t.Fatal("off-link gateway accepted")
	}
	addrs = append(addrs, &net.IPNet{IP: net.IPv4(172, 18, 4, 190), Mask: net.CIDRMask(25, 32)})
	network, err := dockerNetworkForGateway(gw, addrs)
	if err != nil || network.gateway != gw || network.subnet.String() != "172.18.4.128/25" {
		t.Fatalf("unexpected bridge network %+v, err %v", network, err)
	}
}

func TestDockerProxySecuritySettings(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "test-password")
	dir := t.TempDir()
	gdb, err := db.Open(filepath.Join(dir, "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })
	// An existing installation has no Docker preference yet.
	if err := gdb.Create(&model.Setting{Key: "security_settings", Value: `{"subPath":"/sub"}`}).Error; err != nil {
		t.Fatal(err)
	}
	network := &DockerNetwork{gateway: netip.MustParseAddr("172.18.4.254"), subnet: netip.MustParsePrefix("172.18.4.128/25")}
	start := func(n *DockerNetwork) *Server {
		t.Helper()
		s, err := New(gdb, tunnel.NewManager(), hub.New(), Config{
			DataDir: dir, DockerNetwork: n, TrustedProxies: []string{"192.0.2.0/24,::1/128"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := start(network)
	token, _, err := s.authSvc.Login("admin", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	settings := func(method, body string, wantCode int) securitySettingsResponse {
		t.Helper()
		req := httptest.NewRequest(method, "/api/settings/security", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != wantCode {
			t.Fatalf("%s %s: HTTP %d: %s", method, body, rec.Code, rec.Body)
		}
		if s.cfg.DockerNetwork == nil && strings.Contains(rec.Body.String(), `"docker`) {
			t.Fatal("Docker settings exposed outside Docker")
		}
		var result proto.APIEnvelope[securitySettingsResponse]
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Obj
	}
	checkTrust := func(gateway, peer bool) {
		t.Helper()
		for remote, trusted := range map[string]bool{
			"172.18.4.254": gateway, "172.18.4.129": peer, "172.18.4.127": false,
			"192.0.2.3": true, "::1": true,
		} {
			req := httptest.NewRequest("GET", "/", nil)
			req.RemoteAddr = net.JoinHostPort(remote, "1234")
			req.Header.Set("X-Forwarded-Proto", "https")
			req.Header.Set("X-Forwarded-For", "203.0.113.7")
			wantIP := remote
			if trusted {
				wantIP = "203.0.113.7"
			}
			if s.isHTTPS(req) != trusted || s.clientIP(req) != wantIP {
				t.Errorf("remote %s: got HTTPS=%v IP=%s, want HTTPS=%v IP=%s", remote, s.isHTTPS(req), s.clientIP(req), trusted, wantIP)
			}
		}
	}
	cfg := settings("GET", "", 200)
	if cfg.DockerProxyMode != "none" || cfg.DockerGateway != "172.18.4.254" || cfg.DockerSubnet != "172.18.4.128/25" {
		t.Fatalf("initial settings: %+v", cfg)
	}
	checkTrust(false, false)
	settings("PUT", `{"dockerProxyMode":"gateway"}`, 200)
	settings("PUT", `{"subPath":"/feed"}`, 200)
	s = start(network)
	checkTrust(true, false)
	cfg = settings("PUT", `{"dockerProxyMode":"subnet","dockerSubnet":"0.0.0.0/0"}`, 200)
	if cfg.DockerProxyMode != "subnet" || cfg.DockerSubnet != "172.18.4.128/25" {
		t.Fatalf("unexpected saved settings: %+v", cfg)
	}
	checkTrust(true, true)
	settings("PUT", `{"dockerProxyMode":"invalid"}`, 400)
	checkTrust(true, true)
	settings("PUT", `{"dockerProxyMode":"none"}`, 200)
	settings("PUT", `{"subPath":"/feed"}`, 200)
	checkTrust(false, false)
	s = start(nil)
	settings("GET", "", 200)
	settings("PUT", `{"dockerProxyMode":"subnet"}`, 200)
	checkTrust(false, false)
	s = start(network)
	if cfg := settings("GET", "", 200); cfg.DockerProxyMode != "none" {
		t.Fatalf("opt-out lost after restart: %+v", cfg)
	}
	checkTrust(false, false)
	settings("PUT", `{"dockerProxyMode":"gateway"}`, 200)
	checkTrust(true, false)
	s = start(&DockerNetwork{})
	if cfg := settings("GET", "", 200); cfg.DockerProxyMode != "gateway" || cfg.DockerGateway != "" || cfg.DockerSubnet != "" {
		t.Fatalf("unexpected settings without a network: %+v", cfg)
	}
	checkTrust(false, false)
}
