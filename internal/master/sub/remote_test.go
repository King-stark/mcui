package sub

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
)

func TestRemoteURIs(t *testing.T) {
	vmess := `vmess://` + base64.RawURLEncoding.EncodeToString([]byte(`{"ps":"Tokyo","add":"jp.example","port":"443","id":"secret"}`))
	ss := `ss://` + base64.StdEncoding.EncodeToString([]byte(`aes-256-gcm:p@ss.example:8388`))
	text := "# comment\r\nvless://id@hk.example:443?type=ws#Hong%20Kong\r\n" + vmess + "\n" + ss + "\nhy2://key@[2001:db8::1]:8443#UDP\nhttps://ignored.example\n"
	for _, input := range []string{text, base64.StdEncoding.EncodeToString([]byte(text)), base64.RawURLEncoding.EncodeToString([]byte(text))} {
		nodes, err := parseRemote([]byte(input))
		if err != nil || len(nodes) != 4 {
			t.Fatalf("got %d nodes, %v", len(nodes), err)
		}
		for i, name := range []string{"Hong Kong", "Tokyo", "ss.example", "UDP"} {
			if nodes[i].Name != name || nodes[i].Clash != nil || nodes[i].Link == "" {
				t.Fatalf("unexpected URI node %d", i)
			}
		}
		if nodes[1].Link != vmess || nodes[2].Protocol != "shadowsocks" || nodes[3].Protocol != "hysteria2" {
			t.Fatal("lost original URI or protocol normalization")
		}
	}
	for _, invalid := range []string{"", "vmess://broken", "vless://a@b:443#a%0Ab", "javascript://a@b:443", "proxies: []", "proxies: [*missing]"} {
		if _, err := parseRemote([]byte(invalid)); err == nil {
			t.Fatal("accepted invalid subscription")
		}
	}
	if _, err := parseRemote([]byte(strings.Repeat("trojan://p@a:443\n", maxRemoteNodes+1))); !errors.Is(err, errRemoteLimit) {
		t.Fatal("accepted too many nodes")
	}
}

func TestRemoteClashOnlyImportsNodeOptions(t *testing.T) {
	nodes, err := parseRemote([]byte(`mixed-port: 7890
external-controller: forbidden
proxy-providers: {forbidden: {type: file}}
proxies:
  - name: HK
    type: vless
    server: hk.example
    port: '443'
    uuid: secret
    tls: true
    network: ws
    ws-opts: {path: /ws, headers: {Host: hk.example, X-Unsafe: forbidden}, command: forbidden}
    client-key: forbidden
    dialer-proxy: forbidden
    plugin: forbidden
    plugin-opts: {path: forbidden}
  - {name: forbidden, type: direct, server: x, port: 1}
rules: [forbidden]
`))
	if err != nil || len(nodes) != 1 || nodes[0].Link != "" || nodes[0].Name != "HK" || nodes[0].Protocol != "vless" {
		t.Fatalf("wrong Clash nodes: %v", err)
	}
	data, err := json.Marshal(nodes[0].Clash)
	if err != nil || strings.Contains(string(data), "forbidden") || !strings.Contains(string(data), `"Host":"hk.example"`) || nodes[0].Clash["port"] != 443 {
		t.Fatal("did not isolate Clash transport options")
	}
}

func TestRemotePublicIP(t *testing.T) {
	for _, ip := range []string{"0.1.2.3", "127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.100.100.200", "168.63.129.16", "198.18.0.1", "203.0.113.1", "224.0.0.1", "255.255.255.255", "::1", "fe80::1", "fc00::1", "::ffff:127.0.0.1", "64:ff9b::7f00:1", "2002:7f00:1::1", "2001:db8::1"} {
		if remotePublicIP(netip.MustParseAddr(ip)) {
			t.Errorf("allowed %s", ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !remotePublicIP(netip.MustParseAddr(ip)) {
			t.Errorf("denied %s", ip)
		}
	}
}

type remoteRoundTrip func(*http.Request) (*http.Response, error)

func (f remoteRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func remoteResponse(body string) *http.Response {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
}

func TestRemoteFetchGuards(t *testing.T) {
	const source = "https://subscription.example/secret?token=secret"
	calls := 0
	transport := remoteRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if _, ok := req.Context().Deadline(); !ok {
			t.Fatal("missing timeout")
		}
		switch calls {
		case 1:
			resp := remoteResponse("")
			resp.StatusCode, resp.Header = 302, http.Header{"Location": {"https://other.example/secret"}}
			return resp, nil
		case 2:
			return nil, errors.New(source)
		default:
			return remoteResponse(strings.Repeat("x", maxRemoteBytes+1)), nil
		}
	})
	for _, invalid := range []string{"http://host/secret", "https://user:secret@host", "https://host/#secret", "https://%secret"} {
		if _, err := fetchRemote(t.Context(), transport, invalid); err == nil || strings.Contains(err.Error(), "secret") || calls != 0 {
			t.Fatal("unsafe or unredacted URL")
		}
	}
	for i, want := range []error{errRemoteFetch, errRemoteFetch, errRemoteLimit} {
		if _, err := fetchRemote(t.Context(), transport, source); !errors.Is(err, want) || calls != i+1 {
			t.Fatal("redirect, unredacted network error or size limit failure")
		}
	}
}

func TestRemoteSnapshotLifecycle(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "remote.db"))
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := gdb.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })
	svc := NewService(gdb)
	ctx := t.Context()
	const source = "https://example.org/secret"
	const link = "trojan://secret@node.example:443#A"
	row := model.SubscriptionRemote{Name: "feed", URL: source}
	ok := remoteRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != source {
			t.Fatal("lost source URL")
		}
		return remoteResponse(link), nil
	})
	if err := svc.syncRemote(ctx, &row, false, ok); err != nil {
		t.Fatal(err)
	}
	metadata, err := json.Marshal(row)
	if err != nil || strings.Contains(string(metadata), "secret") || row.UpdatedAt <= 0 || row.Count != 1 {
		t.Fatal("wrong remote metadata")
	}
	edit := model.SubscriptionRemote{ID: row.ID, Name: "new"}
	if err := svc.syncRemote(ctx, &edit, false, ok); err != nil || edit.UpdatedAt <= row.UpdatedAt {
		t.Fatalf("update with empty URL: %v", err)
	}
	bad := remoteRoundTrip(func(*http.Request) (*http.Response, error) { return remoteResponse("secret"), nil })
	if err := svc.syncRemote(ctx, &model.SubscriptionRemote{ID: row.ID, Name: "bad", URL: "https://example.org/bad"}, false, bad); !errors.Is(err, errRemoteData) {
		t.Fatal("accepted broken update")
	}
	var got model.SubscriptionRemote
	if err := gdb.First(&got, row.ID).Error; err != nil || got.Name != "new" || got.URL != source || got.UpdatedAt != edit.UpdatedAt || len(got.Entries) != 1 || got.Entries[0].Link != link {
		t.Fatalf("lost snapshot: %v", err)
	}
	stale := remoteRoundTrip(func(req *http.Request) (*http.Response, error) {
		if err := svc.syncRemote(ctx, &model.SubscriptionRemote{ID: row.ID, Name: "winner"}, false, ok); err != nil {
			t.Fatal(err)
		}
		return remoteResponse(link), nil
	})
	if err := svc.syncRemote(ctx, &row, true, stale); !errors.Is(err, ErrRemoteChanged) {
		t.Fatal("stale refresh overwrote a newer edit")
	}
	rows, err := svc.ListRemotes(ctx)
	if err != nil || len(rows) != 1 || rows[0].Name != "winner" || rows[0].URL != "" || rows[0].Entries != nil {
		t.Fatalf("unexpected metadata list: %v", err)
	}
	profile := model.SubscriptionProfile{Name: "disabled", GroupIDs: []uint{1}, RemoteIDs: []uint{row.ID}}
	if err := gdb.Create(&profile).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteRemote(ctx, row.ID); !errors.Is(err, ErrRemoteInUse) {
		t.Fatalf("deleted assigned remote: %v", err)
	}
	if err := svc.DeleteProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteRemote(ctx, row.ID); err != nil {
		t.Fatal(err)
	}
}
