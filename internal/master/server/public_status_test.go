package server_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestPublicStatusPublication(t *testing.T) {
	_, db, h, admin, _ := setupPhase3TestServer(t)
	nodes := []model.Node{{ID: 1, Name: "internal-name", PublicHost: "secret.host", Hostname: "inner", PublicIPv4: "1.2.3.4", Remark: "private-notes"}, {ID: 2, Name: "unlisted"}}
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
		if path == "/status" && code == 200 && (rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Content-Security-Policy") == "") {
			t.Fatal("missing public response policy")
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
	for _, secret := range []string{"internal-name", "secret.host", "unlisted", "1.2.3.4", "inner", "private-notes", "nodeId", "<script>", "<b>1</b>", "/api/", "CPU"} {
		if strings.Contains(page, secret) {
			t.Fatal("unexpected public content", secret)
		}
	}
	for _, expected := range []string{"East &lt;b&gt;", "离线", `class="list"`, `class="dark"`} {
		if !strings.Contains(page, expected) {
			t.Fatal("missing", expected)
		}
	}
	if !strings.Contains(call("GET", "/status?lang=en", "", "", 200), "Offline") {
		t.Fatal("missing translation")
	}
	call("PUT", settings, strings.Replace(body, "true", "false", 1), admin, 200)
	call("GET", "/status", "", "", 404)
	call("PUT", settings, body, admin, 200)
	call("DELETE", "/api/nodes/1", "", admin, 200)
	call("GET", "/status", "", "", 404)
}
