package mita

import (
	"os"
	"slices"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func TestFailedRestartClearsRunningState(t *testing.T) {
	d := NewDriver(t.TempDir())
	if err := d.Restart(t.Context()); err == nil || d.Status().State != proto.CoreUninstalled {
		t.Fatal("restart should preserve uninstalled state")
	}
	if err := os.MkdirAll(d.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(d.bin(), nil, 0600); err != nil {
		t.Fatal(err)
	}
	d.state = proto.CoreRunning
	if err := d.Restart(t.Context()); err == nil {
		t.Fatal("restart without config succeeded")
	}
	if got := d.Status(); got.State != proto.CoreError || got.ErrorMsg == "" {
		t.Fatalf("failed restart status: %+v", got)
	}
	if err := d.Start(t.Context()); err == nil {
		t.Fatal("start incorrectly skipped after failed restart")
	}
}

func TestHotApplyUpdatesTrafficTags(t *testing.T) {
	dir := t.TempDir()
	d := NewDriver(dir)
	if err := os.MkdirAll(d.dir, 0700); err != nil {
		t.Fatal(err)
	}
	spec := proto.DesiredCoreSpec{CoreType: proto.CoreMita, Inbounds: []proto.InboundSpec{{
		Tag: "before", Protocol: proto.ProtocolMieru, Port: 2000,
		Users: []proto.InboundUserSpec{{Email: "alice", Password: "test"}},
	}}}
	_, hash, err := RenderConfig(spec)
	if err != nil {
		t.Fatal(err)
	}
	d.hash, d.state = hash, proto.CoreRunning
	d.inboundTags = []string{"before"}
	spec.Inbounds[0].Tag = "after"
	got, err := d.ApplyState(t.Context(), spec)
	if err != nil || !got.HotApplied {
		t.Fatalf("tag change restarted core: %+v, %v", got, err)
	}
	for _, driver := range []*Driver{d, NewDriver(dir)} {
		if !slices.Equal(driver.inboundTags, []string{"after"}) {
			t.Errorf("tags = %v", driver.inboundTags)
		}
	}
}
