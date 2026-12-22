package service_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/tunnel"
	"github.com/hurried9326/mcui/pkg/proto"
)

func TestAgentUpdateService_StableVsAlphaAndEnrich(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	payload := []byte("fake-agent-binary-v1.2.0-alpha.2")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":   "v1.3.0-beta.1",
					"prerelease": true,
					"draft":      false,
					"assets": []map[string]any{
						{"name": "mcui-agent-linux-amd64", "browser_download_url": srv.URL + "/dl/beta"},
					},
				},
				{
					"tag_name":   "v1.2.0-alpha.2",
					"prerelease": true,
					"draft":      false,
					"assets": []map[string]any{
						{"name": "mcui-agent-linux-amd64", "browser_download_url": srv.URL + "/dl/alpha2", "digest": "sha256:" + hexSum},
					},
				},
				{
					"tag_name":   "v1.1.0",
					"prerelease": false,
					"draft":      false,
					"assets": []map[string]any{
						{"name": "mcui-agent-linux-amd64", "browser_download_url": srv.URL + "/dl/v1.1.0"},
						{"name": "SHA256SUMS", "browser_download_url": srv.URL + "/dl/SHA256SUMS"},
					},
				},
			})
		case "/dl/SHA256SUMS":
			_, _ = w.Write([]byte(hexSum + "  mcui-agent-linux-amd64\n"))
		case "/dl/v1.1.0", "/dl/alpha2":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := service.NewAgentUpdateService(gdb, tunnel.NewManager(), hub.New(), t.TempDir())
	svc.SetReleasesURLForTest(srv.URL + "/releases")

	ctx := context.Background()

	// Default: checkDev is false -> only stable v1.1.0 is selected (beta and alpha ignored).
	settings, err := svc.GetSettings(ctx, true)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.CheckDev {
		t.Fatal("expected CheckDev=false by default")
	}
	if settings.LatestVersion != "v1.1.0" {
		t.Fatalf("expected latest stable v1.1.0, got %q", settings.LatestVersion)
	}

	node := model.Node{
		ID:           1,
		OS:           "linux",
		Arch:         "amd64",
		AgentVersion: "v1.1.0",
	}
	svc.RecordReport(1, proto.AgentReport{AgentVersion: "v1.1.0", CanSelfUpdate: true})
	svc.EnrichNode(&node)
	if node.AgentUpdateAvailable {
		t.Fatal("did not expect update available when already at v1.1.0 on stable channel")
	}
	if !node.AgentCanSelfUpdate {
		t.Fatal("expected AgentCanSelfUpdate=true")
	}

	// Enable checkDev -> alpha v1.2.0-alpha.2 is selected (beta still ignored).
	updated, err := svc.UpdateSettings(ctx, true)
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if !updated.CheckDev || updated.LatestVersion != "v1.2.0-alpha.2" {
		t.Fatalf("expected CheckDev=true and v1.2.0-alpha.2, got %+v", updated)
	}

	node = model.Node{
		ID:           1,
		OS:           "linux",
		Arch:         "amd64",
		AgentVersion: "v1.1.0",
	}
	svc.EnrichNode(&node)
	if !node.AgentUpdateAvailable || node.LatestAgentVersion != "v1.2.0-alpha.2" {
		t.Fatalf("expected update available to v1.2.0-alpha.2, got %+v", node)
	}
}

func TestIsAgentVersionOlder(t *testing.T) {
	cases := []struct {
		cur  string
		want string
		exp  bool
	}{
		{"v1.0.0", "v1.1.0", true},
		{"v1.1.0", "v1.1.0", false},
		{"v1.2.0", "v1.1.0", false},
		{"v1.2.0-alpha.1", "v1.2.0-alpha.2", true},
		{"v1.2.0-alpha.2", "v1.2.0", true},
		{"v1.2.0", "v1.2.0-alpha.9", false},
		{"dev", "v1.0.0", true},
		{"", "v1.0.0-alpha", true},
	}
	for _, tc := range cases {
		if got := service.IsAgentVersionOlder(tc.cur, tc.want); got != tc.exp {
			t.Errorf("IsAgentVersionOlder(%q, %q) = %v, want %v", tc.cur, tc.want, got, tc.exp)
		}
	}
}
