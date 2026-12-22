package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

type batchRPC struct {
	id  uint
	req proto.AgentUpdateRequest
}

type batchTunnel struct {
	calls  chan batchRPC
	resume chan struct{}
}

func (*batchTunnel) IsOnline(id uint) bool { return id != 9 }
func (t *batchTunnel) TriggerAgentUpdate(ctx context.Context, id uint, req proto.AgentUpdateRequest) error {
	t.calls <- batchRPC{id, req}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.resume:
	}
	if id == 2 {
		return errors.New("simulated RPC failure")
	}
	return nil
}

func TestAgentBatchUpdate(t *testing.T) {
	gdb, err := db.Open(filepath.Join(t.TempDir(), "master.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB, _ := gdb.DB(); _ = sqlDB.Close() })
	svc := NewAgentUpdateService(gdb, nil, nil, t.TempDir())
	mock := &batchTunnel{calls: make(chan batchRPC, 20), resume: make(chan struct{})}
	svc.tunnels = mock
	var releases, amd, arm atomic.Int32
	sum := func(arch string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(arch))) }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases":
			releases.Add(1)
			fmt.Fprintf(w, `[{"tag_name":"v2.0.0","assets":[
				{"name":"mcui-agent-linux-amd64","browser_download_url":"http://%s/amd64","digest":"sha256:%s"},
				{"name":"mcui-agent-linux-arm64","browser_download_url":"http://%s/arm64","digest":"sha256:%s"}]}]`, r.Host, sum("amd64"), r.Host, sum("arm64"))
		case "/amd64":
			amd.Add(1)
			fmt.Fprint(w, "amd64")
		case "/arm64":
			arm.Add(1)
			fmt.Fprint(w, "arm64")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	svc.SetReleasesURLForTest(srv.URL + "/releases")
	var ids []uint
	for id := uint(1); id <= 12; id++ {
		n := model.Node{ID: id, Name: fmt.Sprint(id), OS: "linux", Arch: "amd64", AgentVersion: "v1.0.0"}
		switch id {
		case 6, 7:
			n.Arch = "arm64"
		case 8:
			n.AgentVersion = "v2.0.0"
		case 10:
			n.Arch = "386"
		case 12:
			svc.nodeStates[id] = nodeUpdateStatus{State: "updating", StartedAt: time.Now()}
		}
		svc.canSelfUpdate[id] = id != 11
		if err := gdb.Create(&n).Error; err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	ids = append(ids, 99) // missing node
	const target = "v2.0.0"
	for _, invalid := range [][]uint{nil, {0}, {1, 1}} {
		if _, err := svc.TriggerBatchUpdate(t.Context(), invalid, target); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	if _, err := svc.TriggerBatchUpdate(t.Context(), ids, "v1.9.0"); err == nil {
		t.Fatal("did not reject changed target")
	}
	singleCtx, stop := context.WithTimeout(t.Context(), 3*time.Second)
	defer stop()
	if _, err := svc.TriggerNodeUpdate(singleCtx, 1, "v1.9.0"); err == nil {
		t.Fatal("single update accepted a different release")
	}
	if amd.Load() != 0 || len(mock.calls) != 0 || svc.nodeStates[1].State != "" {
		t.Fatal("changed release reserved or dispatched a single update")
	}
	ctx, cancel := context.WithCancel(t.Context())
	batch, err := svc.TriggerBatchUpdate(ctx, ids, target)
	cancel() // closing the page must not cancel background dispatch
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Accepted) != 7 || len(batch.Skipped) != 6 || releases.Load() != 3 {
		t.Fatalf("unexpected batch: %+v, release checks %d", batch, releases.Load())
	}
	if _, err := svc.TriggerNodeUpdate(t.Context(), 1, ""); err == nil {
		t.Fatal("duplicate update admitted")
	}
	seen := make(map[uint]bool)
	for i := 0; i < 7; i++ {
		if i == batchUpdateConcurrency {
			queued := 0
			for _, id := range batch.Accepted {
				n := model.Node{ID: id}
				svc.EnrichNode(&n)
				if n.AgentUpdateID != batch.ID || n.AgentUpdateState != "updating" {
					t.Fatalf("wrong state: %+v", n)
				}
				if n.AgentUpdateQueued {
					queued++
				}
			}
			close(mock.resume)
			if queued != 2 {
				t.Fatalf("expected two queued nodes, got %d", queued)
			}
		}
		select {
		case call := <-mock.calls:
			arch := "amd64"
			if call.id >= 6 {
				arch = "arm64"
			}
			if seen[call.id] || call.id > 7 || call.req.Version != target || call.req.SHA256 != sum(arch) {
				t.Fatalf("unexpected call %+v", call)
			}
			seen[call.id] = true
		case <-time.After(5 * time.Second):
			t.Fatal("missing dispatch")
		}
	}
	if amd.Load() != 1 || arm.Load() != 1 {
		t.Fatalf("downloads amd64=%d arm64=%d", amd.Load(), arm.Load())
	}
	n := model.Node{ID: 2}
	deadline := time.Now().Add(2 * time.Second)
	for n.AgentUpdateState != "failed" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		svc.EnrichNode(&n)
	}
	if n.AgentUpdateError != "simulated RPC failure" {
		t.Fatalf("missing RPC error: %+v", n)
	}
	n = model.Node{ID: 1}
	svc.EnrichNode(&n)
	if n.AgentUpdateState != "updating" {
		t.Fatal("RPC acceptance is not success")
	}
	svc.RecordReport(1, proto.AgentReport{AgentVersion: target, CanSelfUpdate: true})
	svc.EnrichNode(&n)
	if n.AgentUpdateState != "" {
		t.Fatal("target report did not finish update")
	}
}
