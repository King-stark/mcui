package server_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hurried9326/mcui/internal/master/service"
)

func TestAgentBatchUpdateEndpoint(t *testing.T) {
	srv, _, handler, token, _ := setupPhase3TestServer(t)
	panel := httptest.NewServer(handler)
	defer panel.Close()
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"tag_name":"v2.0.0","assets":[{"name":"mcui-agent-linux-amd64","browser_download_url":"https://example.invalid/agent"}]}]`)
	}))
	defer releases.Close()
	srv.AgentUpdateService().SetReleasesURLForTest(releases.URL)
	url := panel.URL + "/api/nodes/agent/batch-update"
	body := map[string]any{"nodeIds": []uint{42}, "targetVersion": "v2.0.0"}
	if status, _ := doAdminJSON[any](t, http.MethodPost, url, "", body); status != http.StatusUnauthorized {
		t.Fatalf("missing session: %d", status)
	}
	if status, _ := doAdminJSON[any](t, http.MethodPost, url, token, map[string]any{}); status != http.StatusBadRequest {
		t.Fatalf("empty request: %d", status)
	}
	status, env := doAdminJSON[service.AgentBatchUpdate](t, http.MethodPost, url, token, body)
	if status != http.StatusAccepted || !env.Success || env.Obj.ID == "" || len(env.Obj.Accepted) != 0 || env.Obj.Skipped[42] == "" {
		t.Fatalf("expected a skipped node, got %d %+v", status, env)
	}
}
