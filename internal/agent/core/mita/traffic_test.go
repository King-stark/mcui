package mita

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func TestMitaTrafficAcrossRestarts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake Mita requires a POSIX shell")
	}
	dir := t.TempDir()
	d := NewDriver(dir)
	if err := os.MkdirAll(d.dir, 0700); err != nil {
		t.Fatal(err)
	}
	// Model a core whose counters survive both process and Agent restarts.
	const fake = `#!/bin/sh
case "$1" in
  version) echo 3.40.0;;
  run) exec sleep 60;;
  status) echo RUNNING;;
  get) cat metrics.json;;
  *) exit 1;;
esac
`
	if err := os.WriteFile(d.bin(), []byte(fake), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.lkg(), []byte(`{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := d.saveInboundTagsLocked([]string{"in"}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	defer func() { _ = d.Stop(ctx) }()
	startAgent := func() {
		t.Helper()
		if err := d.Stop(ctx); err != nil {
			t.Fatal(err)
		}
		d = NewDriver(dir)
		if err := d.RestoreLKG(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check := func(metrics string, up, down int64) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(d.dir, "metrics.json"), []byte(metrics), 0600); err != nil {
			t.Fatal(err)
		}
		users, inbounds, err := d.CollectTraffic(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var wantUsers, wantInbounds map[string]proto.TrafficCounter
		if up != 0 || down != 0 {
			wantUsers = map[string]proto.TrafficCounter{"alice": {Up: up, Down: down}}
			wantInbounds = map[string]proto.TrafficCounter{"in": {Up: up, Down: down}}
		}
		if !maps.Equal(users, wantUsers) || !maps.Equal(inbounds, wantInbounds) {
			t.Fatalf("users=%v inbounds=%v; want up=%d down=%d", users, inbounds, up, down)
		}
	}
	sample := func(up, down int64) string {
		return fmt.Sprintf(`{"users":{"alice":{"UploadBytes":%d,"DownloadBytes":%d}}}`, up, down)
	}

	startAgent()
	check(sample(120_000_000_000, 500), 0, 0) // No Agent snapshot, but Mita has history.
	check(sample(120_000_000_010, 510), 10, 10)
	startAgent()
	check(sample(120_000_000_013, 514), 3, 4)
	oldProcess := d.cmd
	if err := d.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	users, inbounds, err := d.recordTraffic(oldProcess, map[string]proto.TrafficCounter{"alice": {Up: 130_000_000_000}})
	if err != nil || len(users)+len(inbounds) != 0 {
		t.Fatalf("stale poll after restart: users=%v inbounds=%v err=%v", users, inbounds, err)
	}
	check(sample(120_000_000_000, 515), 0, 1) // Restored upload lags the last sample.
	check(sample(120_000_000_005, 517), 5, 2)
	check(`{"users":{}}`, 0, 0)
	startAgent()
	check(sample(120_000_000_006, 520), 1, 3)
	check(sample(120_000_000_006, 520), 0, 0)
	check(sample(0, 0), 0, 0)
	check(sample(7, 8), 7, 8)
}
