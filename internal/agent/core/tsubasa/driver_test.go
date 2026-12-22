package tsubasa

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func TestRejectUnsupportedSettingsBeforeLaunch(t *testing.T) {
	d := NewDriver(t.TempDir())
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d.state, d.version = proto.CoreStopped, "v301.01"
	ib := testInbound()
	ib.Settings = []byte(`{"reorderDepth":128}`)
	_, err := d.ApplyState(t.Context(), proto.DesiredCoreSpec{Inbounds: []proto.InboundSpec{ib}})
	if err == nil || !strings.Contains(err.Error(), "generation 310") || d.Status().State != proto.CoreError {
		t.Fatalf("expected version rejection before launch: %v", err)
	}
}

func TestRevocationSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	d := NewDriver(t.TempDir())
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	d.state = proto.CoreStopped
	old, err := render(testInbound())
	if err != nil {
		t.Fatal(err)
	}
	invalid := testInbound()
	invalid.Settings = []byte(`{"portEnd":1}`)
	invalid.Users = invalid.Users[1:]
	empty := testInbound()
	empty.Users = nil
	for _, inbounds := range [][]proto.InboundSpec{nil, {empty}, {invalid}, {testInbound(), testInbound()}} {
		if err := removeIfPresent(d.lkgBlock()); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(d.lkg(), old.raw, 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := d.ApplyState(ctx, proto.DesiredCoreSpec{Inbounds: inbounds})
		if len(inbounds) == 0 || len(inbounds[0].Users) == 0 {
			if err != nil || !res.Applied || res.ConfigHash != "empty" || d.Status().State != proto.CoreStopped {
				t.Fatalf("empty: %v %+v", err, res)
			}
		} else if err == nil || d.Status().State != proto.CoreError {
			t.Fatal("invalid desired config accepted")
		}
		if _, err := os.Stat(d.lkg()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("stale LKG not removed")
		}
		// Simulate a stale file reappearing after a partial filesystem rollback.
		if err := os.WriteFile(d.lkg(), old.raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := d.RestoreLKG(ctx); err != nil || d.Start(ctx) == nil || d.Restart(ctx) == nil {
			t.Fatalf("failed to block stale config: %v", err)
		}
	}
}

const testTun = `#!/bin/sh
set -eu
[ -z "${TSUBASA_PASSWORD+x}" ] || exit 20
if [ "$1" = "-version" ]; then
  echo "tsubasa-tun 1.0.0-rc.3 (wire protocol 1; go1.26.11 linux/amd64; fec table)"
  exit 0
fi
[ "$1" = "-mode" ] && [ "$2" = "server" ] || exit 21
while [ "$1" != "-peers" ]; do shift; done
[ -s "$2" ] || exit 22
if grep -q start-fail "$2"; then
  echo "tsubasa-tun: listen (udp): address already in use" >&2
  exit 23
fi
trap 'echo stopped > terminated; exit 0' TERM
echo "tsubasa-tun server [udp]: :15300 <- wire | tsub0 -> kernel | gateway=true multi=true" >&2
while :; do sleep 0.05; done
`

func TestDriverLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("helper requires /bin/sh and SIGTERM")
	}
	t.Setenv("TSUBASA_PASSWORD", "must-not-be-inherited")
	ctx := t.Context()
	root := t.TempDir()
	d := NewDriver(root)
	t.Cleanup(func() { _ = d.Stop(context.Background()) })
	if err := d.Install(ctx, localInstall(t, testTun)); err != nil {
		t.Fatal(err)
	}
	if st := d.Status(); !st.Installed || st.State != proto.CoreStopped || st.Version != "v1.0.0-rc.3" || st.ProgressPct != 100 {
		t.Fatalf("installed: %+v", st)
	}
	if d.Start(ctx) == nil {
		t.Fatal("started without peers")
	}
	spec := proto.DesiredCoreSpec{CoreType: proto.CoreTsubasa, Inbounds: []proto.InboundSpec{testInbound()}}
	res, err := d.ApplyState(ctx, spec)
	if err != nil || !res.Applied || res.ConfigHash == "" || d.Status().State != proto.CoreRunning {
		t.Fatalf("apply: %v, %+v, logs %v", err, res, d.RecentLogs(10))
	}
	if st, err := os.Stat(d.lkg()); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("LKG permissions: %v %v", st, err)
	}
	if other, err := d.ApplyState(ctx, spec); err != nil || !other.HotApplied || other.ConfigHash != res.ConfigHash {
		t.Fatalf("reapply: %v %+v", err, other)
	}
	if u, ib, err := d.CollectTraffic(ctx); err != nil || len(u)+len(ib) != 0 {
		t.Fatal("unexpected traffic")
	}
	if err := d.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.dir, "terminated")); err != nil {
		t.Fatal("missing SIGTERM cleanup")
	}
	d = NewDriver(root)
	if err := d.RestoreLKG(ctx); err != nil || d.Status().ConfigHash != res.ConfigHash || d.Status().State != proto.CoreRunning {
		t.Fatalf("restore: %v %+v", err, d.Status())
	}
	broken := strings.Replace(testTun, "1.0.0-rc.3", "1.0.0-rc.4", 1)
	broken = strings.Replace(broken, "if grep -q start-fail", "if true", 1)
	upgrade := localInstall(t, broken)
	upgrade.Version = "v1.0.0-rc.4"
	if err := d.Install(ctx, upgrade); err == nil || d.Status().Version != "v1.0.0-rc.3" || d.Status().State != proto.CoreRunning {
		t.Fatalf("failed upgrade should restore previous running binary: %v %+v", err, d.Status())
	}
	ib := &spec.Inbounds[0]
	ib.Users = append(ib.Users, proto.InboundUserSpec{TunnelIP: "10.9.0.4", Password: "start-fail"})
	if _, err := d.ApplyState(ctx, spec); err == nil || !strings.Contains(err.Error(), "address already in use") || d.Status().State != proto.CoreRunning || d.Status().ConfigHash != res.ConfigHash {
		t.Fatalf("safe rollback: %v %+v", err, d.Status())
	}
	ib.Users = ib.Users[1:]
	if _, err := d.ApplyState(ctx, spec); err == nil || d.Status().State != proto.CoreError || d.Status().ConfigHash != "" || d.Start(ctx) == nil {
		t.Fatalf("revoked peer restored: %v %+v", err, d.Status())
	}
	ib.Users = ib.Users[:1]
	if _, err := d.ApplyState(ctx, spec); err != nil || d.Restart(ctx) != nil {
		t.Fatalf("apply after revocation: %v %+v", err, d.Status())
	}
	ib.Users = nil
	if _, err := d.ApplyState(ctx, spec); err != nil || d.Status().State != proto.CoreStopped || d.Start(ctx) == nil {
		t.Fatal("last peer removal did not stop the server")
	}
	if err := d.Uninstall(ctx); err != nil || d.Status().Installed || d.Status().State != proto.CoreUninstalled {
		t.Fatalf("uninstall: %v %+v", err, d.Status())
	}
}
