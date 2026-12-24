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

func TestOverviewTasksPermissions(t *testing.T) {
	_, db, handler, admin, _ := setupPhase3TestServer(t)
	if err := db.Create(&model.Node{ID: 1, Name: "n", AssetJSON: `{"provider":"private-billing"}`}).Error; err != nil {
		t.Fatal(err)
	}
	for _, scope := range []string{"anonymous", "monitor", "readonly", "admin"} {
		t.Run(scope, func(t *testing.T) {
			auth := admin
			if scope == "monitor" || scope == "readonly" {
				req := httptest.NewRequest("POST", "/api/tokens", strings.NewReader(`{"name":"`+scope+`","scope":"`+scope+`"}`))
				req.Header.Set("Authorization", "Bearer "+admin)
				req.Header.Set("Content-Type", "application/json")
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				var tok proto.APIEnvelope[service.CreatedAPIToken]
				if err := json.Unmarshal(rec.Body.Bytes(), &tok); err != nil || tok.Obj.Plaintext == "" {
					t.Fatal("token setup failed", err)
				}
				auth = tok.Obj.Plaintext
			}
			for _, endpoint := range []struct{ method, path, body, scope string }{
				{"GET", "/api/node-assets", "", "readonly"},
				{"PUT", "/api/nodes/1/asset", `{"provider":"private-billing"}`, "admin"},
				{"GET", "/api/nodes/1/performance?range=7d", "", "monitor"},
				{"PUT", "/api/settings/performance", `{"retentionDays":30}`, "admin"},
				{"GET", "/api/settings/public-status", "", "admin"},
				{"PUT", "/api/settings/public-status", `{"enabled":false,"title":"Private","layout":"cards","theme":"system","nodes":[]}`, "admin"},
				{"GET", "/api/nodes", "", "monitor"},
			} {
				req := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(endpoint.body))
				req.Header.Set("Content-Type", "application/json")
				if scope != "anonymous" {
					req.Header.Set("Authorization", "Bearer "+auth)
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				want := 200
				if scope == "anonymous" {
					want = 401
				} else if scope == "monitor" && endpoint.scope != "monitor" || scope == "readonly" && endpoint.scope == "admin" {
					want = 403
				}
				if rec.Code != want {
					t.Fatalf("%s %s: got %d, want %d", endpoint.method, endpoint.path, rec.Code, want)
				}
				if strings.Contains(rec.Body.String(), "private-billing") != (want == 200 && endpoint.path == "/api/node-assets") {
					t.Fatalf("unexpected asset projection on %s", endpoint.path)
				}
			}
			req := httptest.NewRequest("GET", "/api/overview/tasks", nil)
			if scope != "anonymous" {
				req.Header.Set("Authorization", "Bearer "+auth)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			want := map[string]int{"anonymous": 401, "monitor": 403, "readonly": 200, "admin": 200}[scope]
			if rec.Code != want {
				t.Fatalf("status %d, expected %d", rec.Code, want)
			}
			if want == 200 {
				var result proto.APIEnvelope[[]service.OverviewTask]
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || !result.Success || result.Obj == nil {
					t.Fatal("expected successful empty array", rec.Body.String())
				}
			}
		})
	}
}
