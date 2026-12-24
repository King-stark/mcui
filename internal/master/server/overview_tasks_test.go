package server_test

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestOverviewTasksPermissions(t *testing.T) {
	_, _, handler, admin, _ := setupPhase3TestServer(t)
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
