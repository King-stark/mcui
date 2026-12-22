package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/tunnel"
)

func TestAgentUpdateService_EnsureBinaryCachedFallbackOnUnwritableCacheDir(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "mcui.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })

	payload := []byte("fake-agent-binary-fallback-test")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	// Create a regular file so using it as a parent directory fails os.MkdirAll on all platforms.
	blockingFile := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o644); err != nil {
		t.Fatalf("create blocking file: %v", err)
	}
	unwritableCacheDir := filepath.Join(blockingFile, ".cache")

	svc := NewAgentUpdateService(gdb, tunnel.NewManager(), hub.New(), unwritableCacheDir)
	cached, err := svc.ensureBinaryCached(context.Background(), "v9.9.9-test", AgentReleaseAsset{
		Arch:   "amd64",
		URL:    srv.URL + "/mcui-agent-linux-amd64",
		SHA256: hexSum,
	})
	if err != nil {
		t.Fatalf("ensureBinaryCached expected fallback to temp dir, got error: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Remove(cached.Path)
	})

	wantDir := filepath.Join(os.TempDir(), "mcui-agent-cache")
	if filepath.Dir(cached.Path) != wantDir {
		t.Fatalf("expected cached binary in fallback dir %q, got %q", wantDir, cached.Path)
	}
	if cached.Size != int64(len(payload)) || cached.SHA256 != hexSum {
		t.Fatalf("unexpected cached binary metadata: %+v", cached)
	}
}
