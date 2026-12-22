package singbox

import (
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

func TestFailedRestartClearsRunningState(t *testing.T) {
	d := NewDriver(t.TempDir())
	if err := d.Restart(t.Context()); err == nil || d.Status().State != proto.CoreUninstalled {
		t.Fatal("restart should preserve uninstalled state")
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
