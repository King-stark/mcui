package tsubasa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

var _ core.Driver = (*Driver)(nil)

type Driver struct {
	mu                      sync.Mutex
	dir                     string
	state                   proto.CoreState
	version, hash, errorMsg string
	installing              bool
	progress                int
	httpClient              *http.Client
	logs                    *core.RingLog
	cmd                     *exec.Cmd
	done                    chan struct{}
}

func NewDriver(dataDir string) *Driver {
	dir, _ := filepath.Abs(filepath.Join(dataDir, "cores", "tsubasa"))
	d := &Driver{
		dir: dir, state: proto.CoreUninstalled, logs: core.NewRingLog(500),
		httpClient: netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true),
	}
	if st, err := os.Stat(d.bin()); err == nil && st.Mode().IsRegular() {
		d.state = proto.CoreStopped
		d.version, err = probeVersion(context.Background(), d.bin())
		if err != nil {
			d.failLocked(err)
		}
	}
	return d
}

func (d *Driver) Type() proto.CoreType      { return proto.CoreTsubasa }
func (d *Driver) bin() string               { return filepath.Join(d.dir, "tsubasa-tun") }
func (d *Driver) lkg() string               { return filepath.Join(d.dir, "config.lkg.json") }
func (d *Driver) lkgBlock() string          { return filepath.Join(d.dir, "config.lkg.blocked") }
func (d *Driver) RecentLogs(n int) []string { return d.logs.Tail(n) }

func (d *Driver) Status() proto.CoreStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	state := d.state
	if d.installing {
		state = proto.CoreInstalling
	}
	st, err := os.Stat(d.bin())
	return proto.CoreStatus{
		CoreType: d.Type(), State: state, Installed: err == nil && st.Mode().IsRegular(),
		Version: d.version, ConfigHash: d.hash, ProgressPct: d.progress, ErrorMsg: d.errorMsg,
	}
}

func (d *Driver) CollectTraffic(context.Context) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	// Local control counters are not integrated with MCUI traffic accounting.
	return nil, nil, nil
}

func (d *Driver) failLocked(err error) error {
	if d.cmd == nil && d.state != proto.CoreUninstalled {
		d.state = proto.CoreError
	}
	d.errorMsg = err.Error()
	d.logs.Append(d.errorMsg)
	return err
}

func (d *Driver) Start(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.restoreLocked(ctx, false)
}

func (d *Driver) Restart(ctx context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	return d.restoreLocked(ctx, false)
}

func (d *Driver) Stop(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	return nil
}

func (d *Driver) Uninstall(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.installing {
		return errors.New("Tsubasa installation in progress")
	}
	d.stopLocked()
	if err := os.RemoveAll(d.dir); err != nil {
		return d.failLocked(err)
	}
	d.state, d.version, d.hash, d.progress = proto.CoreUninstalled, "", "", 0
	return nil
}

func (d *Driver) stopLocked() {
	if d.cmd != nil {
		// The server reverts ip_forward and gateway NAT rules on SIGTERM.
		proc := d.cmd.Process
		d.cmd = nil
		if err := proc.Signal(syscall.SIGTERM); err != nil && !errors.Is(err, os.ErrProcessDone) {
			d.logs.Append("Tsubasa SIGTERM: " + err.Error())
			_ = proc.Kill()
		}
		select {
		case <-d.done:
		case <-time.After(5 * time.Second):
			d.logs.Append("Tsubasa did not exit after SIGTERM; killing process")
			_ = proc.Kill()
			<-d.done
		}
		d.done = nil
	}
	if d.state != proto.CoreUninstalled {
		d.state = proto.CoreStopped
	}
	d.errorMsg = ""
}

func serverEnv() []string {
	// An inherited TSUBASA_PASSWORD would enable a shared, unbound peer.
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.HasPrefix(strings.ToUpper(key), "TSUBASA_") {
			env = append(env, entry)
		}
	}
	return env
}

// os/exec serializes writes to a shared stdout/stderr writer and drains it
// before Wait returns, including the final diagnostic on a startup failure.
type serverLog struct {
	logs    *core.RingLog
	ready   chan struct{}
	partial bytes.Buffer
	last    string
}

func (l *serverLog) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		part, rest, newline := bytes.Cut(p, []byte("\n"))
		l.partial.Write(part)
		if newline || l.partial.Len() >= 64<<10 {
			l.flush()
		}
		p = rest
	}
	return n, nil
}

func (l *serverLog) flush() {
	if l.partial.Len() == 0 {
		return
	}
	l.last = strings.TrimSpace(l.partial.String())
	l.partial.Reset()
	l.logs.Append(l.last)
	// v1.0.0-rc.3 prints this after TUN, gateway setup and the UDP bind.
	if strings.Contains(l.last, "tsubasa-tun server [udp]:") && strings.Contains(l.last, "multi=true") {
		select {
		case l.ready <- struct{}{}:
		default:
		}
	}
}

func (d *Driver) launchLocked(ctx context.Context, cfg *serverConfig) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := cfg.settings.ValidateVersion(d.version); err != nil {
		return err
	}
	peers, err := writeSecret(d.dir, cfg.peers())
	if err != nil {
		return err
	}
	defer os.Remove(peers)
	// With local control enabled, reload must still be able to read the
	// validated peers after startup. Pass an open, read-only descriptor
	// rather than leaving another copy of the passwords on disk.
	var peerFile *os.File
	if cfg.settings.Control {
		peerFile, err = os.Open(peers)
		if err != nil {
			return err
		}
		defer peerFile.Close()
		peers = "/proc/self/fd/3"
	}
	cmd := exec.Command(d.bin(), cfg.args(peers)...)
	if peerFile != nil {
		cmd.ExtraFiles = []*os.File{peerFile}
	}
	cmd.Dir, cmd.Env = d.dir, serverEnv()
	output := &serverLog{logs: d.logs, ready: make(chan struct{}, 1)}
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = output, output, time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	d.cmd, d.done = cmd, done
	var exitErr error
	go func() {
		err := cmd.Wait()
		output.flush()
		exitErr = fmt.Errorf("tsubasa-tun exited (%v): %s", err, output.last)
		close(done)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.cmd == cmd {
			d.cmd, d.done = nil, nil
			d.failLocked(exitErr)
		}
	}()
	select {
	case <-output.ready:
		d.state, d.errorMsg, d.hash = proto.CoreRunning, "", cfg.hash
		return nil
	case <-done:
		d.cmd, d.done = nil, nil
		return exitErr
	case <-ctx.Done():
		d.stopLocked()
		return ctx.Err()
	case <-time.After(10 * time.Second):
		d.stopLocked()
		return errors.New("tsubasa-tun startup timed out waiting for UDP listener; check core logs")
	}
}
