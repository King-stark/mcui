//go:build linux

package tsubasa

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"testing"
	"time"

	"github.com/hurried9326/mcui/pkg/proto"
)

// Opt in inside an isolated network namespace with loopback up and /dev/net/tun.
func TestRealTsubasa(t *testing.T) {
	archive := os.Getenv("MCUI_TEST_TSUBASA_ARCHIVE")
	if archive == "" {
		t.Skip("set MCUI_TEST_TSUBASA_ARCHIVE and MCUI_TEST_TSUBASA_SHA256")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	d := NewDriver(dir)
	defer d.Stop(context.Background())
	if err := d.Install(ctx, proto.InstallCoreRequest{
		CoreType: proto.CoreTsubasa, Version: "v1.0.0-rc.3", ArchivePath: archive,
		SHA256: os.Getenv("MCUI_TEST_TSUBASA_SHA256"),
	}); err != nil {
		t.Fatal(err)
	}
	spec := proto.DesiredCoreSpec{CoreType: proto.CoreTsubasa, Inbounds: []proto.InboundSpec{{
		Tag: "tunnel", Protocol: proto.ProtocolTsubasa, Listen: "127.0.0.1", Port: 15300,
		Settings: json.RawMessage(`{"gateway":false,"portEnd":15301,"maxRate":"100M"}`),
		Users: []proto.InboundUserSpec{
			{Email: "a@example.com", Password: `quote"#and\slash`, TunnelIP: "10.9.0.2"},
			{Email: "b@example.com", Password: "other-client-secret", TunnelIP: "10.9.0.3"},
		},
	}}}
	checkRunning := func(d *Driver) {
		t.Helper()
		if st := d.Status(); st.State != proto.CoreRunning {
			t.Fatalf("not running: %+v", st)
		}
		for _, addr := range []string{"127.0.0.1:15300", "127.0.0.1:15301"} {
			if conn, err := net.ListenPacket("udp", addr); err == nil {
				conn.Close()
				t.Fatalf("%s not bound", addr)
			}
		}
	}
	if _, err := d.ApplyState(ctx, spec); err != nil {
		t.Fatal(err, d.RecentLogs(10))
	}
	checkRunning(d)
	if err := d.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	restored := NewDriver(dir)
	defer restored.Stop(context.Background())
	if err := restored.RestoreLKG(ctx); err != nil {
		t.Fatal(err)
	}
	checkRunning(restored)
	spec.Inbounds[0].Users = nil
	if _, err := restored.ApplyState(ctx, spec); err != nil {
		t.Fatal(err)
	}
	if restored.Status().State != proto.CoreStopped {
		t.Fatal("server still running after revocation")
	}
	clean := NewDriver(dir)
	defer clean.Stop(context.Background())
	if err := clean.RestoreLKG(ctx); err != nil || clean.Status().State == proto.CoreRunning {
		t.Fatalf("unexpected state after revocation: %+v, %v", clean.Status(), err)
	}
}
