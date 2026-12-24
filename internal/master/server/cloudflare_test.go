package server_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestCloudflareCredentialAccess(t *testing.T) {
	_, db, h, admin, _ := setupPhase3TestServer(t)
	const path = "/api/cloudflare-credentials"
	const input = `{"name":"example.org","token":"example-dns-secret"}`
	call := func(method, path, body, auth string, code int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+auth)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != code || strings.Contains(rec.Body.String(), "example-dns-secret") {
			t.Fatalf("unexpected status %d or secret in %s response", rec.Code, path)
		}
		return rec.Body.Bytes()
	}
	var token proto.APIEnvelope[service.CreatedAPIToken]
	if err := json.Unmarshal(call("POST", "/api/tokens", `{"name":"reader","scope":"readonly"}`, admin, 201), &token); err != nil {
		t.Fatal(err)
	}
	var item proto.APIEnvelope[service.CloudflareCredentialView]
	if err := json.Unmarshal(call("POST", path, input, admin, 200), &item); err != nil || item.Obj.ID == "" {
		t.Fatal(err)
	}
	entry := path + "/" + item.Obj.ID
	call("GET", path, "", admin, 200)
	call("PUT", entry, input, admin, 200)
	for method, target := range map[string]string{"GET": path, "POST": path, "PUT": entry, "DELETE": entry} {
		call(method, target, input, token.Obj.Plaintext, 403)
	}
	call("DELETE", entry, "", admin, 200)
	for _, target := range []string{path, "/api/certificates"} {
		var empty proto.APIEnvelope[[]json.RawMessage]
		if err := json.Unmarshal(call("GET", target, "", admin, 200), &empty); err != nil || empty.Obj == nil || len(empty.Obj) != 0 {
			t.Fatalf("%s should return an empty array", target)
		}
	}
	var logs []model.AuditLog
	if err := db.Where("action LIKE ?", "cert.credential.%").Find(&logs).Error; err != nil || len(logs) < 3 {
		t.Fatal("missing audit logs", err)
	}
	raw, _ := json.Marshal(logs)
	if strings.Contains(string(raw), "example-dns-secret") {
		t.Fatal("credential in audit")
	}
}
