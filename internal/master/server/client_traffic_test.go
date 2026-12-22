package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestClientTrafficEndpoint(t *testing.T) {
	_, gdb, handler, admin, _ := setupPhase3TestServer(t)
	cl := model.Client{Email: "test@test", SubID: "test-sub", Password: "test-password", Up: 7}
	if err := gdb.Create(&cl).Error; err != nil {
		t.Fatal(err)
	}
	token := func(scope string) string {
		t.Helper()
		created, err := service.NewAPITokenService(gdb).Create(service.CreateAPITokenInput{Name: scope, Scope: scope})
		if err != nil {
			t.Fatal(err)
		}
		return created.Plaintext
	}
	path := fmt.Sprintf("/api/clients/%d/traffic", cl.ID)
	for _, tc := range []struct {
		url, auth string
		code      int
	}{
		{path, "", http.StatusUnauthorized},
		{path, token("monitor"), http.StatusForbidden},
		{path + "?range=7d", token("readonly"), http.StatusOK},
		{path + "?range=all", admin, http.StatusBadRequest},
		{"/api/clients/0/traffic", admin, http.StatusBadRequest},
		{"/api/clients/9999/traffic", admin, http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.url, nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", "Bearer "+tc.auth)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("GET %s: got %d, want %d", tc.url, rec.Code, tc.code)
		}
		if rec.Code == http.StatusOK {
			var response proto.APIEnvelope[service.ClientTraffic]
			if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil || !response.Success || response.Obj.UsedBytes != 7 || len(response.Obj.Series) != 28 || response.Obj.TotalUp != 0 {
				t.Fatalf("unexpected response: %+v, %v", response, err)
			}
			if rec.Header().Get("Cache-Control") != "no-store" || strings.Contains(rec.Body.String(), cl.SubID) || strings.Contains(rec.Body.String(), cl.Password) {
				t.Fatal("traffic response must not be cacheable or include credentials")
			}
		}
	}
}
