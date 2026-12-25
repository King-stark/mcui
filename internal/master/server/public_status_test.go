package server_test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestPublicStatusPublication(t *testing.T) {
	_, db, h, admin, _ := setupPhase3TestServer(t)
	now := time.Now().UnixMilli()
	nodes := []model.Node{
		{ID: 1, Name: "internal-name", PublicHost: "secret.host", Hostname: "inner", PublicIPv4: "1.2.3.4", Remark: "private-notes", CPUPercent: 42.5, MemUsed: 3, MemTotal: 4, DiskUsed: 9, DiskTotal: 10, LastSeenAt: now},
		{ID: 2, Name: "unlisted"},
	}
	if err := db.Create(&nodes).Error; err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body, token string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("%s: got %d, want %d: %s", path, rec.Code, code, rec.Body.String())
		}
		if path == "/status" && code == 200 {
			csp := rec.Header().Get("Content-Security-Policy")
			if rec.Header().Get("Cache-Control") != "no-store" || csp == "" || !strings.Contains(csp, "img-src data:") {
				t.Fatalf("missing or invalid public response policy: csp=%q", csp)
			}
		}
		return rec.Body.String()
	}
	const settings = "/api/settings/public-status"
	const body = `{"enabled":true,"theme":"dark","layout":"list","title":"<script>title</script>","nodes":[{"nodeId":1,"alias":"East <b>1</b>"}]}`
	call("GET", "/status", "", "", 404)
	call("GET", settings, "", "", 401)
	call("PUT", settings, body, "", 401)
	for _, bad := range []string{strings.Replace(body, `"nodeId":1`, `"nodeId":123`, 1), strings.Replace(body, "dark", "custom", 1), strings.Replace(body, "East <b>1</b>", " ", 1), strings.Replace(body, `"theme"`, `"ip":true,"theme"`, 1)} {
		call("PUT", settings, bad, admin, 400)
	}
	call("PUT", settings, body, admin, 200)
	page := call("GET", "/status", "", "", 200)
	for _, secret := range []string{"internal-name", "secret.host", "unlisted", "1.2.3.4", "inner", "private-notes", "nodeId", "<script>", "<b>1</b>", "/api/", "CPU", "ZgotmplZ"} {
		if strings.Contains(page, secret) {
			t.Fatal("unexpected public content", secret)
		}
	}
	for _, expected := range []string{"East &lt;b&gt;", "离线", `class="list"`, `class="dark"`, `class="state-down"`, "所有节点当前离线", `data:image/svg+xml,`} {
		if !strings.Contains(page, expected) {
			t.Fatal("missing", expected)
		}
	}
	enPage := call("GET", "/status?lang=en", "", "", 200)
	for _, expected := range []string{"Offline", "Major Outage", "Refresh now"} {
		if !strings.Contains(enPage, expected) {
			t.Fatal("missing translation", expected)
		}
	}
	// Enable metrics and cards layout with system theme; node is still offline so metrics stay hidden.
	metricsBody := `{"enabled":true,"theme":"system","layout":"cards","cpu":true,"memory":true,"disk":true,"title":"Edge Status","nodes":[{"nodeId":1,"alias":"Edge A"}]}`
	call("PUT", settings, metricsBody, admin, 200)
	cardsPage := call("GET", "/status?lang=en", "", "", 200)
	for _, expected := range []string{`class="system"`, `class="cards cols-1"`, "Offline · Metrics unavailable", "prefers-color-scheme: dark"} {
		if !strings.Contains(cardsPage, expected) {
			t.Fatal("missing cards/metrics element", expected)
		}
	}
	for _, hidden := range []string{"42.5%", "75.0%", "90.0%", "ZgotmplZ"} {
		if strings.Contains(cardsPage, hidden) {
			t.Fatal("unexpected offline metric", hidden)
		}
	}
	call("PUT", settings, strings.Replace(body, "true", "false", 1), admin, 200)
	call("GET", "/status", "", "", 404)
	call("PUT", settings, body, admin, 200)
	call("DELETE", "/api/nodes/1", "", admin, 200)
	call("GET", "/status", "", "", 404)
}
