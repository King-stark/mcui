package server_test

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	agentcfg "github.com/hurried9326/mcui/internal/agent/config"
	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/internal/agent/core/xray"
	agenttunnel "github.com/hurried9326/mcui/internal/agent/tunnel"
	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/dist"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/server"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/sub"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	sscrypto "github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/proto"
)

func buildFakeXrayZip(t *testing.T) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, err := zw.Create("xray")
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	// Fake xray binary supporting `version`, `run -test`, `run -config`, and `api statsquery`.
	script := `#!/usr/bin/env sh
case "$1" in
  version)
    echo "Xray 26.10.31 (Xray, Penetrates Everything.)"
    exit 0
    ;;
  run)
    if [ "$2" = "-test" ]; then
      exit 0
    fi
    trap 'exit 0' TERM INT
    while :; do sleep 1; done
    ;;
  api)
    echo '{"stat":[{"name":"user>>>alice@example.com>>>traffic>>>uplink","value":1024},{"name":"user>>>alice@example.com>>>traffic>>>downlink","value":4096}]}'
    exit 0
    ;;
esac
exit 0
`
	if _, err := f.Write([]byte(script)); err != nil {
		t.Fatalf("write fake xray script: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func doAdminJSON[T any](t *testing.T, method, url, token string, reqBody any) (int, proto.APIEnvelope[T]) {
	t.Helper()
	var reader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, url, err)
	}
	defer resp.Body.Close()
	var env proto.APIEnvelope[T]
	_ = json.NewDecoder(resp.Body).Decode(&env)
	return resp.StatusCode, env
}

func pickFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen free port: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestFullWorkflow_BareAgent_RemoteInstallCore_MultiInboundClientSub(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	tunnels := tunnel.NewManager()
	wsHub := hub.New()
	srv, err := server.New(gdb, tunnels, wsHub, server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Login with seeded admin
	code, loginEnv := doAdminJSON[map[string]any](t, http.MethodPost, ts.URL+"/api/auth/login", "", map[string]string{
		"username": "admin",
		"password": "admin",
	})
	if code != http.StatusOK || !loginEnv.Success {
		t.Fatalf("login failed: HTTP %d %+v", code, loginEnv)
	}
	adminToken, _ := loginEnv.Obj["token"].(string)
	if adminToken == "" {
		t.Fatal("missing admin session token")
	}
	for _, method := range []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305"} {
		status, key := doAdminJSON[map[string]string](t, http.MethodPost, ts.URL+"/api/xray/shadowsocks-2022-key", adminToken, map[string]string{"method": method})
		if status != http.StatusOK || !key.Success {
			t.Fatalf("generate %s key: HTTP %d %s", method, status, key.Msg)
		}
		if err := sscrypto.ValidateShadowsocks2022Key(method, key.Obj["password"]); err != nil {
			t.Fatal(err)
		}
	}

	// 2. Create Node on Master
	code, createNodeEnv := doAdminJSON[service.NodeWithEnroll](t, http.MethodPost, ts.URL+"/api/nodes", adminToken, service.CreateNodeInput{
		Name:       "tokyo-01",
		PublicHost: "tyo.example.com",
	})
	if code != http.StatusCreated || !createNodeEnv.Success {
		t.Fatalf("create node failed: HTTP %d %+v", code, createNodeEnv)
	}
	nodeID := createNodeEnv.Obj.Node.ID

	// 3. Boot bare Agent (0 cores installed)
	agentDir := filepath.Join(t.TempDir(), "agent")
	agentCfg := &agentcfg.Config{
		MasterURL:   ts.URL,
		EnrollToken: createNodeEnv.Obj.EnrollToken,
		DataDir:     agentDir,
	}
	xrayDrv := xray.NewDriver(agentDir)
	cores := core.NewManager(xrayDrv)
	agentClient := agenttunnel.NewClient(filepath.Join(agentDir, "agent.json"), agentCfg, cores)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		_ = agentClient.RunLoop(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-agentDone:
		case <-time.After(5 * time.Second):
			t.Error("agent tunnel did not stop during test cleanup")
		}
		stopCtx, stopCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopCancel()
		cores.StopAll(stopCtx)
	})

	// Wait for bare agent to come online
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		_, listEnv := doAdminJSON[[]model.Node](t, http.MethodGet, ts.URL+"/api/nodes", adminToken, nil)
		if len(listEnv.Obj) == 1 && listEnv.Obj[0].Online && len(listEnv.Obj[0].Cores) == 1 {
			break
		}
		time.Sleep(60 * time.Millisecond)
	}

	// 4. Verify Inbound creation is rejected BEFORE Xray Core is installed
	ibPort := pickFreePort(t)
	code, prematureIb := doAdminJSON[model.Inbound](t, http.MethodPost, ts.URL+"/api/inbounds", adminToken, service.InboundInput{
		NodeID:   nodeID,
		CoreType: proto.CoreXray,
		Protocol: proto.ProtocolVLESS,
		Port:     ibPort,
	})
	if code == http.StatusCreated || !strings.Contains(prematureIb.Msg, "not installed") {
		t.Fatalf("expected inbound creation before core install to be rejected, got HTTP %d msg=%q", code, prematureIb.Msg)
	}

	// 5. Serve fake Xray release archive + SHA256 and trigger Remote Core Install from Master
	zipBytes, zipSHA := buildFakeXrayZip(t)
	releaseSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_, _ = w.Write([]byte(`[{"tag_name":"v26.10.31","prerelease":false,"draft":false}]`))
		case "/Xray-linux-64.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		}
	}))
	defer releaseSrv.Close()
	xrayDrv.SetHTTPClientForTest(releaseSrv.Client())
	srv.CoreService().SetReleasesURLForTest(releaseSrv.URL + "/releases")
	srv.CoreService().SetArchiveURLForTest(releaseSrv.URL + "/Xray-linux-64.zip")
	srv.CoreService().SetSHA256ForTest(zipSHA)

	code, installEnv := doAdminJSON[proto.CoreStatus](t, http.MethodPost, ts.URL+"/api/nodes/1/cores/install", adminToken, service.InstallNodeCoreInput{
		CoreType: proto.CoreXray,
		Version:  "v26.10.31",
	})
	if code != http.StatusAccepted || !installEnv.Success {
		t.Fatalf("install core failed: HTTP %d %+v", code, installEnv)
	}

	// Wait for Agent to finish installing Xray and report Installed=true, State=stopped
	var installed bool
	deadline = time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		_, nodeEnv := doAdminJSON[model.Node](t, http.MethodGet, ts.URL+"/api/nodes/1", adminToken, nil)
		if len(nodeEnv.Obj.Cores) == 1 && nodeEnv.Obj.Cores[0].Installed && nodeEnv.Obj.Cores[0].InstalledVersion == "v26.10.31" {
			installed = true
			break
		}
		time.Sleep(80 * time.Millisecond)
	}
	if !installed {
		t.Fatal("timed out waiting for remote Xray core installation to complete")
	}

	// 6. Generate Reality keys & create VLESS+Reality Inbound on the newly installed Xray core
	_, rkEnv := doAdminJSON[map[string]string](t, http.MethodPost, ts.URL+"/api/xray/reality-keys", adminToken, nil)
	streamJSON, _ := json.Marshal(map[string]any{
		"network":  "tcp",
		"security": "reality",
		"realitySettings": map[string]any{
			"dest":        "www.microsoft.com:443",
			"serverNames": []string{"www.microsoft.com"},
			"privateKey":  rkEnv.Obj["privateKey"],
			"publicKey":   rkEnv.Obj["publicKey"],
			"shortIds":    []string{rkEnv.Obj["shortId"]},
		},
	})
	code, ibEnv := doAdminJSON[model.Inbound](t, http.MethodPost, ts.URL+"/api/inbounds", adminToken, service.InboundInput{
		NodeID:         nodeID,
		CoreType:       proto.CoreXray,
		Remark:         "TYO-Reality",
		Port:           ibPort,
		Protocol:       proto.ProtocolVLESS,
		StreamSettings: streamJSON,
	})
	if code != http.StatusCreated || !ibEnv.Success {
		t.Fatalf("create inbound after core install failed: HTTP %d %+v", code, ibEnv)
	}

	// 7. Create centralized Client on Master bound to that Inbound
	code, clEnv := doAdminJSON[model.Client](t, http.MethodPost, ts.URL+"/api/clients", adminToken, service.ClientInput{
		Email:      "alice@example.com",
		SubID:      "alice-sub-01",
		Flow:       "xtls-rprx-vision",
		InboundIDs: []uint{ibEnv.Obj.ID},
	})
	if code != http.StatusCreated || !clEnv.Success {
		t.Fatalf("create client failed: HTTP %d %+v", code, clEnv)
	}

	// Verify Xray core transitioned to RUNNING and traffic accounting accumulates
	var coreRunning bool
	var trafficAccumulated bool
	deadline = time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		_, nodeEnv := doAdminJSON[model.Node](t, http.MethodGet, ts.URL+"/api/nodes/1", adminToken, nil)
		if len(nodeEnv.Obj.Cores) == 1 && nodeEnv.Obj.Cores[0].State == proto.CoreRunning {
			coreRunning = true
		}
		_, clientsEnv := doAdminJSON[[]model.Client](t, http.MethodGet, ts.URL+"/api/clients", adminToken, nil)
		if len(clientsEnv.Obj) == 1 && clientsEnv.Obj[0].Up >= 1024 && clientsEnv.Obj[0].Down >= 4096 {
			trafficAccumulated = true
		}
		if coreRunning && trafficAccumulated {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !coreRunning {
		t.Fatal("expected Xray core to transition to running after inbound & client were reconciled")
	}
	if !trafficAccumulated {
		t.Fatal("expected centralized client traffic to accumulate from Agent report")
	}

	// 8. Fetch public Subscription URL and verify VLESS Reality URI
	subResp, err := http.Get(ts.URL + "/sub/alice-sub-01?format=raw")
	if err != nil {
		t.Fatalf("GET /sub/alice-sub-01: %v", err)
	}
	defer subResp.Body.Close()
	subBody, _ := io.ReadAll(subResp.Body)
	subText := string(subBody)
	if !strings.HasPrefix(subText, "vless://"+clEnv.Obj.UUID+"@tyo.example.com:") || !strings.Contains(subText, "security=reality") {
		t.Fatalf("unexpected subscription output: %q", subText)
	}

	// 9. Fetch Admin client links endpoint and verify node metadata is included
	code, linksEnv := doAdminJSON[sub.SubscriptionBundle](t, http.MethodGet, ts.URL+"/api/clients/1/links", adminToken, nil)
	if code != http.StatusOK || !linksEnv.Success {
		t.Fatalf("GET /api/clients/1/links failed: HTTP %d %+v", code, linksEnv)
	}
	if len(linksEnv.Obj.LinkItems) != 1 || linksEnv.Obj.LinkItems[0].NodeName != "tokyo-01" || linksEnv.Obj.LinkItems[0].Link != subText {
		t.Fatalf("unexpected linkItems in client links response: %+v", linksEnv.Obj.LinkItems)
	}

	if linksEnv.Obj.Preview != nil {
		t.Fatal("default links response should not include diagnostics")
	}
	code, previewEnv := doAdminJSON[sub.SubscriptionBundle](t, http.MethodGet, ts.URL+"/api/clients/1/links?preview=1", adminToken, nil)
	preview := previewEnv.Obj.Preview
	if code != http.StatusOK || preview == nil || len(preview.Rows) != 1 || preview.Rows[0].Raw != "included" {
		t.Fatalf("unexpected links preview: HTTP %d %+v", code, preview)
	}

	// An ordinary report must not undo an explicit stop with configured inbounds.
	stopAt := time.Now().UnixMilli()
	code, stopped := doAdminJSON[proto.CoreStatus](t, "POST", ts.URL+"/api/nodes/1/cores/action", adminToken, map[string]string{"action": "stop"})
	if code != http.StatusOK || stopped.Obj.State != proto.CoreStopped {
		t.Fatalf("stop failed: %+v", stopped)
	}
	deadline = time.Now().Add(12 * time.Second)
	for time.Now().Before(deadline) {
		_, node := doAdminJSON[model.Node](t, "GET", ts.URL+"/api/nodes/1", adminToken, nil)
		if node.Obj.LastSeenAt > stopAt+4000 {
			if node.Obj.Cores[0].State != proto.CoreStopped {
				t.Fatal("manual stop undone by telemetry report")
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("did not receive reports after explicit stop")
}

func TestSPARoutingFallbackAndBoundaries(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	handler := srv.Handler()

	// API, missing assets, and invalid /sub or /dl paths must not fall back to SPA HTML.
	for _, tc := range []struct {
		path       string
		wantStatus int
	}{
		{"/api/does-not-exist", http.StatusNotFound},
		{"/assets/nonexistent-bundle.js", http.StatusNotFound},
		{"/sub/", http.StatusNotFound},
		{"/dl/", http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.wantStatus {
			t.Fatalf("GET %s status = %d, want %d", tc.path, rec.Code, tc.wantStatus)
		}
	}

	indexBytes, err := fs.ReadFile(dist.Assets, "index.html")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("CI requires a built frontend before running SPA tests")
		}
		t.Skip("internal/master/dist/index.html not embedded (run via make test)")
	}

	// Master only rewrites HTML. Vite's nested preload lists must not point
	// at /assets or prepend the build-time root to bare assets/... paths (#1).
	rootAsset := regexp.MustCompile(`["']/?assets/[^"']+\.(js|css)["']`)
	chunks, err := fs.Glob(dist.Assets, "assets/*.js")
	if err != nil || len(chunks) == 0 {
		t.Fatalf("missing built JS chunks: %v", err)
	}
	for _, chunk := range chunks {
		data, err := dist.Assets.ReadFile(chunk)
		if err != nil {
			t.Fatal(err)
		}
		if ref := rootAsset.Find(data); ref != nil {
			t.Errorf("%s references %s outside the panel base path", chunk, ref)
		}
	}

	for _, spaPath := range []string{"/", "/overview", "/nodes", "/nodes/1", "/inbounds", "/clients", "/routing", "/settings", "/settings?tab=audit", "/login"} {
		req := httptest.NewRequest(http.MethodGet, spaPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", spaPath, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("GET %s Content-Type = %q, want text/html", spaPath, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("GET %s Cache-Control = %q, want no-cache", spaPath, cc)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "nonce-") {
			t.Fatalf("GET %s Content-Security-Policy = %q, want CSP with nonce", spaPath, csp)
		}
		// Extract nonce and verify the body matches index.html with nonce injected on <script> tags.
		const nonceMarker = "'nonce-"
		idx := strings.Index(csp, nonceMarker)
		if idx < 0 {
			t.Fatalf("missing nonce in CSP %q", csp)
		}
		rest := csp[idx+len(nonceMarker):]
		nonce, _, _ := strings.Cut(rest, "'")
		wantHTML := strings.ReplaceAll(string(indexBytes), "<script>", `<script nonce="`+nonce+`">`)
		if rec.Body.String() != wantHTML {
			t.Fatalf("GET %s body did not match nonce-injected index.html", spaPath)
		}
	}

	for _, icon := range []struct {
		path       string
		wantCTPart string
	}{
		{"/favicon.svg", "svg"},
		{"/favicon.ico", "icon"},
		{"/apple-touch-icon.png", "image/png"},
	} {
		if _, err := fs.Stat(dist.Assets, strings.TrimPrefix(icon.path, "/")); err != nil {
			continue
		}
		req := httptest.NewRequest(http.MethodGet, icon.path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", icon.path, rec.Code)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=86400" {
			t.Fatalf("GET %s Cache-Control = %q, want public, max-age=86400", icon.path, cc)
		}
		if ct := strings.ToLower(rec.Header().Get("Content-Type")); !strings.Contains(ct, icon.wantCTPart) {
			t.Fatalf("GET %s Content-Type = %q, want substring %q", icon.path, ct, icon.wantCTPart)
		}
		etag := rec.Header().Get("ETag")
		if etag == "" {
			t.Fatalf("GET %s missing ETag header", icon.path)
		}
		notModReq := httptest.NewRequest(http.MethodGet, icon.path, nil)
		notModReq.Header.Set("If-None-Match", etag)
		notModRec := httptest.NewRecorder()
		handler.ServeHTTP(notModRec, notModReq)
		if notModRec.Code != http.StatusNotModified {
			t.Fatalf("GET %s with matching ETag status = %d, want 304", icon.path, notModRec.Code)
		}
	}

	if entries, err := fs.ReadDir(dist.Assets, "assets"); err == nil {
		var jsAsset string
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".js") {
				jsAsset = "assets/" + entry.Name()
				if info, ierr := entry.Info(); ierr == nil && info.Size() >= 1024 {
					break
				}
			}
		}
		if jsAsset != "" {
			rawAsset, _ := fs.ReadFile(dist.Assets, jsAsset)
			gzReq := httptest.NewRequest(http.MethodGet, "/"+jsAsset, nil)
			gzReq.Header.Set("Accept-Encoding", "gzip, br")
			gzRec := httptest.NewRecorder()
			handler.ServeHTTP(gzRec, gzReq)
			if gzRec.Code != http.StatusOK {
				t.Fatalf("GET /%s gzip status = %d, want 200", jsAsset, gzRec.Code)
			}
			if gzRec.Header().Get("Content-Encoding") != "gzip" {
				t.Fatalf("GET /%s Content-Encoding = %q, want gzip", jsAsset, gzRec.Header().Get("Content-Encoding"))
			}
			if !strings.Contains(gzRec.Header().Get("Vary"), "Accept-Encoding") {
				t.Fatalf("GET /%s missing Vary: Accept-Encoding", jsAsset)
			}
			gr, gerr := gzip.NewReader(bytes.NewReader(gzRec.Body.Bytes()))
			if gerr != nil {
				t.Fatalf("gzip.NewReader(%s): %v", jsAsset, gerr)
			}
			decoded, derr := io.ReadAll(gr)
			_ = gr.Close()
			if derr != nil || !bytes.Equal(decoded, rawAsset) {
				t.Fatalf("GET /%s decoded gzip body did not match raw asset", jsAsset)
			}

			plainReq := httptest.NewRequest(http.MethodGet, "/"+jsAsset, nil)
			plainReq.Header.Set("Accept-Encoding", "gzip;q=0")
			plainRec := httptest.NewRecorder()
			handler.ServeHTTP(plainRec, plainReq)
			if plainRec.Header().Get("Content-Encoding") != "" {
				t.Fatalf("GET /%s with gzip;q=0 returned Content-Encoding = %q", jsAsset, plainRec.Header().Get("Content-Encoding"))
			}
		}
	}

	bpSrv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir(), BasePath: "/panel"})
	if err != nil {
		t.Fatalf("server.New with basePath: %v", err)
	}
	for _, path := range []string{"/panel/routing", "/panel/settings?tab=audit", "/panel/clients"} {
		rec := httptest.NewRecorder()
		bpSrv.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `src="/panel/assets/`) {
			t.Errorf("GET %s did not load the prefixed entry module", path)
		}
	}
	bpReq := httptest.NewRequest(http.MethodGet, "/panel/overview", nil)
	bpRec := httptest.NewRecorder()
	bpSrv.Handler().ServeHTTP(bpRec, bpReq)
	if bpRec.Code != http.StatusOK {
		t.Fatalf("GET /panel/overview status = %d, want 200", bpRec.Code)
	}
	bpBody := bpRec.Body.String()
	for _, want := range []string{`href="/panel/favicon.svg"`, `href="/panel/favicon.ico"`, `href="/panel/apple-touch-icon.png"`} {
		if strings.Contains(string(indexBytes), strings.Replace(want, "/panel/", "/", 1)) && !strings.Contains(bpBody, want) {
			t.Fatalf("basePath HTML did not rewrite icon link to %s", want)
		}
	}
}

func TestGetClientLinks_IncludesNodeName(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler := srv.Handler()

	doReq := func(method, target, token string, body any) *httptest.ResponseRecorder {
		t.Helper()
		var reader io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("marshal body: %v", err)
			}
			reader = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, target, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	loginRec := doReq(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin",
		"password": "admin",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login HTTP %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var loginEnv proto.APIEnvelope[map[string]any]
	if err := json.NewDecoder(loginRec.Body).Decode(&loginEnv); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	token, _ := loginEnv.Obj["token"].(string)

	nodeRec := doReq(http.MethodPost, "/api/nodes", token, service.CreateNodeInput{
		Name:       "uktest",
		PublicHost: "uk.example.com",
	})
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node HTTP %d: %s", nodeRec.Code, nodeRec.Body.String())
	}
	var nodeEnv proto.APIEnvelope[service.NodeWithEnroll]
	if err := json.NewDecoder(nodeRec.Body).Decode(&nodeEnv); err != nil {
		t.Fatalf("decode node: %v", err)
	}
	nodeID := nodeEnv.Obj.Node.ID

	if err := gdb.Create(&model.NodeCore{
		NodeID:           nodeID,
		CoreType:         proto.CoreXray,
		Installed:        true,
		InstalledVersion: "v26.10.31",
		State:            proto.CoreStopped,
	}).Error; err != nil {
		t.Fatalf("seed node core: %v", err)
	}

	ibRec := doReq(http.MethodPost, "/api/inbounds", token, service.InboundInput{
		NodeID:   nodeID,
		CoreType: proto.CoreXray,
		Remark:   "UK-Reality",
		Port:     443,
		Protocol: proto.ProtocolVLESS,
	})
	if ibRec.Code != http.StatusCreated {
		t.Fatalf("create inbound HTTP %d: %s", ibRec.Code, ibRec.Body.String())
	}
	var ibEnv proto.APIEnvelope[model.Inbound]
	if err := json.NewDecoder(ibRec.Body).Decode(&ibEnv); err != nil {
		t.Fatalf("decode inbound: %v", err)
	}

	clRec := doReq(http.MethodPost, "/api/clients", token, service.ClientInput{
		Email:      "bob@example.com",
		SubID:      "bob-sub-01",
		InboundIDs: []uint{ibEnv.Obj.ID},
	})
	if clRec.Code != http.StatusCreated {
		t.Fatalf("create client HTTP %d: %s", clRec.Code, clRec.Body.String())
	}
	var clEnv proto.APIEnvelope[model.Client]
	if err := json.NewDecoder(clRec.Body).Decode(&clEnv); err != nil {
		t.Fatalf("decode client: %v", err)
	}

	linksRec := doReq(http.MethodGet, fmt.Sprintf("/api/clients/%d/links", clEnv.Obj.ID), token, nil)
	if linksRec.Code != http.StatusOK {
		t.Fatalf("GET /api/clients/1/links HTTP %d: %s", linksRec.Code, linksRec.Body.String())
	}
	var linksEnv proto.APIEnvelope[sub.SubscriptionBundle]
	if err := json.NewDecoder(linksRec.Body).Decode(&linksEnv); err != nil {
		t.Fatalf("decode links: %v", err)
	}
	if !linksEnv.Success || len(linksEnv.Obj.LinkItems) != 1 || len(linksEnv.Obj.Links) != 1 {
		t.Fatalf("unexpected bundle: %+v", linksEnv.Obj)
	}
	item := linksEnv.Obj.LinkItems[0]
	if item.NodeName != "uktest" || item.InboundRemark != "UK-Reality" || item.Link != linksEnv.Obj.Links[0] {
		t.Fatalf("unexpected link item: %+v", item)
	}
}

func TestInstallScript_SupportsSystemdAndOpenRC(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "https://panel.example.com:2053/install-agent.sh", nil)
	req.Host = "panel.example.com:2053"
	req.Header.Set("X-Forwarded-Proto", "https")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /install-agent.sh status = %d, want 200", rec.Code)
	}
	script := rec.Body.String()
	for _, want := range []string{
		`#!/usr/bin/env sh`,
		`MASTER_URL='https://panel.example.com:2053'`,
		`SERVICE_NAME="${MCUI_AGENT_SERVICE:-mcui-agent}"`,
		`--token|--master|--service)`,
		`^mcui-agent(-[a-z0-9][a-z0-9_-]{0,35})?$`,
		`BIN_PATH="/usr/local/bin/${SERVICE_NAME}"`,
		`CFG_DIR="/etc/${SERVICE_NAME}"`,
		`DATA_DIR="/var/lib/${SERVICE_NAME}"`,
		`SYSTEMD_PATH="/etc/systemd/system/${SYSTEMD_UNIT}"`,
		`OPENRC_PATH="/etc/init.d/${SERVICE_NAME}"`,
		`apk add --no-cache ca-certificates`,
		`curl -fsSL`,
		`wget -q --no-check-certificate`,
		`rc-service "$SERVICE_NAME" start`,
		`rc-service "$SERVICE_NAME" restart`,
		`rc-service "$SERVICE_NAME" stop`,
		`rc-update add "$SERVICE_NAME" default`,
		`rc-update del "$SERVICE_NAME" default`,
		`pidfile="/run/\${RC_SVCNAME}.pid"`,
		`supervisor="supervise-daemon"`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("install script missing %q", want)
		}
	}

	if runtime.GOOS == "linux" {
		if shBin, err := exec.LookPath("sh"); err == nil {
			cmd := exec.Command(shBin, "-n")
			cmd.Stdin = strings.NewReader(script)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("sh -n failed: %v: %s", err, string(out))
			}

			for _, badSvc := range []string{"sshd", "mcui-agent-", "mcui-agent-UPPER", "mcui-agent-../x", "mcui-agent--bad"} {
				vcmd := exec.Command(shBin, "-s", "--", "uninstall", "--service", badSvc)
				vcmd.Stdin = strings.NewReader(script)
				out, err := vcmd.CombinedOutput()
				if err == nil {
					t.Fatalf("expected --service %q to be rejected", badSvc)
				}
				if !strings.Contains(string(out), "--service must be") {
					t.Fatalf("unexpected error for --service %q: %s", badSvc, string(out))
				}
			}
		}
	}
}

func TestSubscriptionSubIDWithReservedPathCharacters(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	if _, err := service.NewClientService(gdb, nil).CreateClient(context.Background(), service.ClientInput{
		Email: "reserved-subid@example.com",
		SubID: "client?team#one",
	}); err != nil {
		t.Fatalf("create client with reserved SubID characters: %v", err)
	}
	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/sub/client%3Fteam%23one", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET encoded subscription path status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Profile-Title"); got != "reserved-subid@example.com" {
		t.Fatalf("Profile-Title = %q, want client matching encoded SubID", got)
	}
}

func TestSubscriptionHeaderNegotiationAndCustomSubPath(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "admin")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "sub-custom.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})

	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler := srv.Handler()
	subOnlyHandler := srv.SubscriptionHandler()

	doAdmin := func(method, target, token string, body any) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		}
		req := httptest.NewRequest(method, target, reader)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	loginRec := doAdmin(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin",
		"password": "admin",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login HTTP %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var loginEnv proto.APIEnvelope[map[string]any]
	_ = json.NewDecoder(loginRec.Body).Decode(&loginEnv)
	token, _ := loginEnv.Obj["token"].(string)

	nodeRec := doAdmin(http.MethodPost, "/api/nodes", token, service.CreateNodeInput{
		Name:       "sg-01",
		PublicHost: "sg.example.com",
	})
	var nodeEnv proto.APIEnvelope[service.NodeWithEnroll]
	_ = json.NewDecoder(nodeRec.Body).Decode(&nodeEnv)
	nodeID := nodeEnv.Obj.Node.ID

	if err := gdb.Create(&model.NodeCore{
		NodeID:           nodeID,
		CoreType:         proto.CoreXray,
		Installed:        true,
		InstalledVersion: "v26.10.31",
		State:            proto.CoreStopped,
	}).Error; err != nil {
		t.Fatalf("seed core: %v", err)
	}

	ibRec := doAdmin(http.MethodPost, "/api/inbounds", token, service.InboundInput{
		NodeID:   nodeID,
		CoreType: proto.CoreXray,
		Remark:   "SG-VLESS",
		Port:     443,
		Protocol: proto.ProtocolVLESS,
	})
	var ibEnv proto.APIEnvelope[model.Inbound]
	_ = json.NewDecoder(ibRec.Body).Decode(&ibEnv)

	clRec := doAdmin(http.MethodPost, "/api/clients", token, service.ClientInput{
		Email:      "subuser@example.com",
		SubID:      "subuser-01",
		TotalBytes: 10 * 1024 * 1024 * 1024,
		InboundIDs: []uint{ibEnv.Obj.ID},
	})
	if clRec.Code != http.StatusCreated {
		t.Fatalf("create client HTTP %d: %s", clRec.Code, clRec.Body.String())
	}

	// 1. Browser Accept: text/html receives the HTML status page
	browserReq := httptest.NewRequest(http.MethodGet, "https://panel.example.com/sub/subuser-01", nil)
	browserReq.Host = "panel.example.com"
	browserReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	browserReq.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	browserRec := httptest.NewRecorder()
	handler.ServeHTTP(browserRec, browserReq)
	if browserRec.Code != http.StatusOK {
		t.Fatalf("browser GET /sub/subuser-01 status = %d", browserRec.Code)
	}
	if ct := browserRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("browser Content-Type = %q, want text/html", ct)
	}
	if !strings.Contains(browserRec.Body.String(), "subuser@example.com") || !strings.Contains(browserRec.Body.String(), "10.00 GB") {
		t.Fatalf("browser HTML missing user or quota info:\n%s", browserRec.Body.String())
	}

	// 2. ?format=info returns JSON summary
	infoReq := httptest.NewRequest(http.MethodGet, "/sub/subuser-01?format=info", nil)
	infoRec := httptest.NewRecorder()
	handler.ServeHTTP(infoRec, infoReq)
	if infoRec.Code != http.StatusOK || !strings.HasPrefix(infoRec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("?format=info unexpected response: %d %q", infoRec.Code, infoRec.Header().Get("Content-Type"))
	}
	var info sub.SubscriptionInfo
	if err := json.NewDecoder(infoRec.Body).Decode(&info); err != nil {
		t.Fatalf("decode info JSON: %v", err)
	}
	if info.Email != "subuser@example.com" || info.NodeCount != 1 || info.RemainingBytes != 10*1024*1024*1024 {
		t.Fatalf("unexpected SubscriptionInfo: %+v", info)
	}

	// 3. Header-based negotiation: Accept yaml / json, and proxy UA overrides Accept: text/html
	yamlReq := httptest.NewRequest(http.MethodGet, "/sub/subuser-01", nil)
	yamlReq.Header.Set("Accept", "application/yaml")
	yamlRec := httptest.NewRecorder()
	handler.ServeHTTP(yamlRec, yamlReq)
	if !strings.HasPrefix(yamlRec.Header().Get("Content-Type"), "text/yaml") || !strings.Contains(yamlRec.Body.String(), "proxies:") {
		t.Fatalf("Accept application/yaml failed: %q %s", yamlRec.Header().Get("Content-Type"), yamlRec.Body.String())
	}

	jsonReq := httptest.NewRequest(http.MethodGet, "/sub/subuser-01", nil)
	jsonReq.Header.Set("Accept", "application/json")
	jsonRec := httptest.NewRecorder()
	handler.ServeHTTP(jsonRec, jsonReq)
	if !strings.HasPrefix(jsonRec.Header().Get("Content-Type"), "application/json") || !strings.Contains(jsonRec.Body.String(), `"outbounds"`) {
		t.Fatalf("Accept application/json failed: %q %s", jsonRec.Header().Get("Content-Type"), jsonRec.Body.String())
	}

	clashReq := httptest.NewRequest(http.MethodGet, "/sub/subuser-01", nil)
	clashReq.Header.Set("User-Agent", "clash-verge/v2.0")
	clashReq.Header.Set("Accept", "text/html, */*")
	clashRec := httptest.NewRecorder()
	handler.ServeHTTP(clashRec, clashReq)
	if !strings.HasPrefix(clashRec.Header().Get("Content-Type"), "text/yaml") {
		t.Fatalf("proxy UA with text/html Accept should return text/yaml, got %q", clashRec.Header().Get("Content-Type"))
	}

	headReq := httptest.NewRequest(http.MethodHead, "/sub/subuser-01", nil)
	headReq.Header.Set("User-Agent", "clash-verge/v2.0")
	headRec := httptest.NewRecorder()
	handler.ServeHTTP(headRec, headReq)
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 || headRec.Header().Get("Subscription-Userinfo") == "" {
		t.Fatalf("HEAD request unexpected: code=%d len=%d userinfo=%q", headRec.Code, headRec.Body.Len(), headRec.Header().Get("Subscription-Userinfo"))
	}

	// 4. Customize panelBasePath, subPath, and subBaseUrl together
	secRec := doAdmin(http.MethodPut, "/api/settings/security", token, service.SecuritySettings{
		PanelBasePath:      "/panel-sec",
		SubPath:            "/feed/v1",
		SubBaseURL:         "https://sub.example.com:2096",
		SubRateLimitPerMin: 30,
		SubLogEnabled:      true,
	})
	if secRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/settings/security HTTP %d: %s", secRec.Code, secRec.Body.String())
	}

	// Old /sub path must 404 on SubscriptionHandler and root panel paths must 404
	oldSubRec := httptest.NewRequest(http.MethodGet, "/sub/subuser-01", nil)
	oldSubW := httptest.NewRecorder()
	subOnlyHandler.ServeHTTP(oldSubW, oldSubRec)
	if oldSubW.Code != http.StatusNotFound {
		t.Fatalf("old /sub path on SubscriptionHandler = %d, want 404", oldSubW.Code)
	}

	rootPanelRec := httptest.NewRecorder()
	handler.ServeHTTP(rootPanelRec, httptest.NewRequest(http.MethodGet, "/api/auth/me", nil))
	if rootPanelRec.Code != http.StatusNotFound {
		t.Fatalf("unprefixed panel path when panelBasePath set = %d, want 404", rootPanelRec.Code)
	}

	// Custom subPath works on BOTH main Handler (without panelBasePath) and standalone SubscriptionHandler
	for _, h := range []http.Handler{handler, subOnlyHandler} {
		req := httptest.NewRequest(http.MethodGet, "/feed/v1/subuser-01", nil)
		req.Header.Set("User-Agent", "mihomo/1.19")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/yaml") {
			t.Fatalf("GET /feed/v1/subuser-01 unexpected: code=%d ct=%q", rec.Code, rec.Header().Get("Content-Type"))
		}
		if got := rec.Header().Get("Profile-Web-Page-Url"); got != "https://sub.example.com:2096/feed/v1/subuser-01" {
			t.Fatalf("Profile-Web-Page-Url = %q, want dedicated domain + custom subPath", got)
		}
	}
}

func TestPatchNodeAgentService_ConflictAndPartialUpdate(t *testing.T) {
	t.Setenv("MCUI_ADMIN_USER", "admin")
	t.Setenv("MCUI_ADMIN_PASS", "test-pass-1234")
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if sqlDB, err := gdb.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	srv, err := server.New(gdb, tunnel.NewManager(), hub.New(), server.Config{BinDir: t.TempDir()})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	handler := srv.Handler()

	doAdmin := func(method, target, token string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, target, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	loginRec := doAdmin(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin", "password": "test-pass-1234",
	})
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login HTTP %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var loginEnv proto.APIEnvelope[map[string]any]
	_ = json.NewDecoder(loginRec.Body).Decode(&loginEnv)
	token, _ := loginEnv.Obj["token"].(string)

	nodeRec := doAdmin(http.MethodPost, "/api/nodes", token, map[string]string{
		"name": "multi-host", "publicHost": "m.example.com", "remark": "rack-1",
	})
	if nodeRec.Code != http.StatusCreated {
		t.Fatalf("create node HTTP %d: %s", nodeRec.Code, nodeRec.Body.String())
	}
	var created proto.APIEnvelope[service.NodeWithEnroll]
	_ = json.NewDecoder(nodeRec.Body).Decode(&created)
	id := created.Obj.Node.ID

	// Missing agentService is rejected with 400.
	if rec := doAdmin(http.MethodPatch, fmt.Sprintf("/api/nodes/%d/agent-service", id), token, map[string]string{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing agentService HTTP %d, want 400: %s", rec.Code, rec.Body.String())
	}

	// Non-existent node returns 404.
	if rec := doAdmin(http.MethodPatch, "/api/nodes/99999/agent-service", token, map[string]string{"agentService": "mcui-agent-a"}); rec.Code != http.StatusNotFound {
		t.Fatalf("missing node HTTP %d, want 404: %s", rec.Code, rec.Body.String())
	}

	// Admin A patches agentService with matching expectedAgentService "".
	recA := doAdmin(http.MethodPatch, fmt.Sprintf("/api/nodes/%d/agent-service", id), token, map[string]string{
		"agentService":         "mcui-agent-node2",
		"expectedAgentService": "",
	})
	if recA.Code != http.StatusOK {
		t.Fatalf("PATCH agent-service HTTP %d: %s", recA.Code, recA.Body.String())
	}
	var envA proto.APIEnvelope[model.Node]
	_ = json.NewDecoder(recA.Body).Decode(&envA)
	if envA.Obj.AgentService != "mcui-agent-node2" || envA.Obj.PublicHost != "m.example.com" || envA.Obj.Remark != "rack-1" {
		t.Fatalf("unexpected node after PATCH: %+v", envA.Obj)
	}

	// Admin B submits stale expectedAgentService "" and receives 409 Conflict with latest node.
	recB := doAdmin(http.MethodPatch, fmt.Sprintf("/api/nodes/%d/agent-service", id), token, map[string]string{
		"agentService":         "mcui-agent-node3",
		"expectedAgentService": "",
	})
	if recB.Code != http.StatusConflict {
		t.Fatalf("stale PATCH HTTP %d, want 409: %s", recB.Code, recB.Body.String())
	}
	var envB proto.APIEnvelope[model.Node]
	_ = json.NewDecoder(recB.Body).Decode(&envB)
	if envB.Obj.AgentService != "mcui-agent-node2" {
		t.Fatalf("409 payload agentService = %q, want mcui-agent-node2", envB.Obj.AgentService)
	}

	// Partial PUT /api/nodes/{id} preserves omitted publicHost, remark, and agentService.
	putRec := doAdmin(http.MethodPut, fmt.Sprintf("/api/nodes/%d", id), token, map[string]string{
		"name": "multi-host-renamed",
	})
	if putRec.Code != http.StatusOK {
		t.Fatalf("partial PUT HTTP %d: %s", putRec.Code, putRec.Body.String())
	}
	var putEnv proto.APIEnvelope[model.Node]
	_ = json.NewDecoder(putRec.Body).Decode(&putEnv)
	if putEnv.Obj.Name != "multi-host-renamed" || putEnv.Obj.PublicHost != "m.example.com" || putEnv.Obj.Remark != "rack-1" || putEnv.Obj.AgentService != "mcui-agent-node2" {
		t.Fatalf("partial PUT overwrote omitted fields: %+v", putEnv.Obj)
	}

	// Verify node.agent_service audit log exists.
	auditRec := doAdmin(http.MethodGet, "/api/audit-logs?action=node.agent_service&limit=10", token, nil)
	if auditRec.Code != http.StatusOK || !strings.Contains(auditRec.Body.String(), "node.agent_service") {
		t.Fatalf("expected node.agent_service audit log, got HTTP %d: %s", auditRec.Code, auditRec.Body.String())
	}
}
