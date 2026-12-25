package mita

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/pkg/mieru"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

type Driver struct {
	mu                      sync.Mutex
	dir                     string
	state                   proto.CoreState
	version, hash, errorMsg string
	progress                int
	cmd                     *exec.Cmd
	done                    chan struct{}
	logs                    *core.RingLog
	httpClient              *http.Client
	previous                map[string]proto.TrafficCounter
	inboundTags             []string
}

func NewDriver(dataDir string) *Driver {
	dir, _ := filepath.Abs(filepath.Join(dataDir, "cores", "mita"))
	d := &Driver{
		dir:        dir,
		state:      proto.CoreUninstalled,
		logs:       core.NewRingLog(500),
		httpClient: netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true),
	}
	if st, err := os.Stat(d.bin()); err == nil && !st.IsDir() {
		d.state = proto.CoreStopped
		d.version = version(d.bin())
	}
	d.loadInboundTagsLocked()
	return d
}

// SetHTTPClientForTest overrides the archive download HTTP client in tests.
func (d *Driver) SetHTTPClientForTest(client *http.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.httpClient = client
}
func (d *Driver) bin() string             { return filepath.Join(d.dir, "mita") }
func (d *Driver) cfg() string             { return filepath.Join(d.dir, "config.json") }
func (d *Driver) lkg() string             { return filepath.Join(d.dir, "config.lkg.json") }
func (d *Driver) lkgBlock() string        { return filepath.Join(d.dir, "config.lkg.blocked") }
func (d *Driver) socket() string          { return filepath.Join(d.dir, "mita.sock") }
func (d *Driver) inboundTagsPath() string { return filepath.Join(d.dir, "inbound-tags.json") }
func (d *Driver) metricsSnapshotPath() string {
	return filepath.Join(d.dir, "metrics-snapshot.json")
}

func (d *Driver) loadInboundTagsLocked() {
	raw, err := os.ReadFile(d.inboundTagsPath())
	if err != nil {
		return
	}
	var tags []string
	if json.Unmarshal(raw, &tags) == nil {
		d.inboundTags = tags
	}
}

func (d *Driver) saveInboundTagsLocked(tags []string) error {
	if slices.Equal(tags, d.inboundTags) {
		return nil
	}
	raw, err := json.Marshal(tags)
	if err != nil {
		return err
	}
	if err := writeSnapshot(d.inboundTagsPath(), raw); err != nil {
		return fmt.Errorf("save Mita inbound tags: %w", err)
	}
	d.inboundTags = tags
	return nil
}

func (d *Driver) env() []string {
	return append(os.Environ(), "MITA_CONFIG_JSON_FILE="+d.cfg(), "MITA_UDS_PATH="+d.socket())
}
func (d *Driver) Type() proto.CoreType { return proto.CoreMita }
func (d *Driver) Status() proto.CoreStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := os.Stat(d.bin())
	return proto.CoreStatus{CoreType: proto.CoreMita, Installed: err == nil, State: d.state, Version: d.version, ErrorMsg: d.errorMsg, ProgressPct: d.progress, ConfigHash: d.hash}
}
func (d *Driver) RecentLogs(n int) []string { return d.logs.Tail(n) }

var versionRE = regexp.MustCompile(`\b[0-9]+\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.-]+)?`)

func version(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, path, "version").CombinedOutput()
	if err != nil {
		return ""
	}
	v := versionRE.FindString(string(b))
	if v == "" {
		return ""
	}
	return "v" + v
}
func (d *Driver) Install(ctx context.Context, req proto.InstallCoreRequest) (retErr error) {
	req.SHA256 = strings.TrimSpace(req.SHA256)
	if len(req.SHA256) != sha256.Size*2 {
		return errors.New("mita SHA-256 must be 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(req.SHA256); err != nil {
		return errors.New("mita SHA-256 must be 64 hexadecimal characters")
	}
	if _, err := netutil.ValidateHTTPURL(req.ArchiveURL, true); err != nil {
		return fmt.Errorf("invalid mita download URL: %w", err)
	}
	d.mu.Lock()
	if d.state == proto.CoreInstalling {
		d.mu.Unlock()
		return errors.New("mita installation already in progress")
	}
	previous := d.state
	d.state = proto.CoreInstalling
	d.errorMsg = ""
	d.progress = 1
	d.mu.Unlock()
	defer func() {
		if retErr != nil {
			d.mu.Lock()
			if d.state == proto.CoreInstalling {
				d.state = previous
			}
			d.errorMsg = retErr.Error()
			d.progress = 0
			d.mu.Unlock()
		}
	}()
	if err := os.MkdirAll(d.dir, 0700); err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, req.ArchiveURL, nil)
	if err != nil {
		return err
	}
	d.mu.Lock()
	client := d.httpClient
	d.mu.Unlock()
	if client == nil {
		client = netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true)
	}
	resp, err := client.Do(request)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp(d.dir, "download-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	buf := make([]byte, 64*1024)
	var count int64
	for {
		n, e := resp.Body.Read(buf)
		if n > 0 {
			if _, err = io.MultiWriter(f, h).Write(buf[:n]); err != nil {
				f.Close()
				return err
			}
			count += int64(n)
			if count > 256<<20 {
				f.Close()
				return errors.New("archive too large")
			}
			if resp.ContentLength > 0 {
				d.mu.Lock()
				d.progress = 5 + int(count*80/resp.ContentLength)
				d.mu.Unlock()
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			f.Close()
			return e
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), req.SHA256) {
		return errors.New("mita archive SHA-256 mismatch")
	}
	archive, err := os.Open(f.Name())
	if err != nil {
		return err
	}
	defer archive.Close()
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var staged string
	for {
		header, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if header.Name != "mita" && header.Name != "./mita" {
			continue
		}
		if staged != "" || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > 128<<20 {
			return errors.New("invalid mita archive entry")
		}
		tmp, e := os.CreateTemp(d.dir, "mita-stage-*")
		if e != nil {
			return e
		}
		staged = tmp.Name()
		defer os.Remove(staged)
		_, e = io.Copy(tmp, tr)
		if e == nil {
			e = tmp.Chmod(0755)
		}
		closeErr := tmp.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	if staged == "" {
		return errors.New("mita binary missing in archive")
	}
	ver := version(staged)
	if ver == "" {
		return errors.New("mita version probe failed")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	running := previous == proto.CoreRunning
	oldVersion := d.version
	backup := filepath.Join(d.dir, "mita.previous")
	_ = os.Remove(backup)
	hasBackup := false
	if _, statErr := os.Stat(d.bin()); statErr == nil {
		if err = os.Link(d.bin(), backup); err != nil {
			return fmt.Errorf("backup existing mita: %w", err)
		}
		hasBackup = true
		defer os.Remove(backup)
	} else if !os.IsNotExist(statErr) {
		return statErr
	}
	if running {
		d.stopLocked()
	}
	if err = os.Rename(staged, d.bin()); err != nil {
		if running {
			_ = d.startLocked()
		}
		return err
	}
	d.version = ver
	d.progress = 100
	d.state = proto.CoreStopped
	if running {
		if err = d.startLocked(); err != nil {
			upgradeErr := err
			if hasBackup {
				if restoreErr := os.Rename(backup, d.bin()); restoreErr != nil {
					return errors.Join(upgradeErr, fmt.Errorf("restore previous binary: %w", restoreErr))
				}
				d.version = oldVersion
				if restoreErr := d.startLocked(); restoreErr != nil {
					return errors.Join(upgradeErr, fmt.Errorf("restart previous binary: %w", restoreErr))
				}
			}
			return upgradeErr
		}
	}
	return nil
}
func (d *Driver) Uninstall(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	if err := os.RemoveAll(d.dir); err != nil {
		return err
	}
	d.state = proto.CoreUninstalled
	d.version = ""
	d.hash = ""
	d.previous = nil
	return nil
}
func (d *Driver) Start(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreRunning {
		return nil
	}
	if _, err := os.Stat(d.lkgBlock()); err == nil {
		return errors.New("mita configuration revoked; re-apply desired state")
	}
	return d.startLocked()
}
func (d *Driver) Stop(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	if d.state != proto.CoreUninstalled {
		d.state = proto.CoreStopped
	}
	return nil
}
func (d *Driver) Restart(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return errors.New("mita is not installed")
	}
	if _, err := os.Stat(d.lkgBlock()); err == nil {
		return errors.New("mita configuration revoked; re-apply desired state")
	}
	d.stopLocked()
	d.state = proto.CoreStopped
	if err := d.startLocked(); err != nil {
		d.state = proto.CoreError
		d.errorMsg = err.Error()
		return err
	}
	return nil
}
func (d *Driver) cli(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, d.bin(), args...)
	cmd.Dir = d.dir
	cmd.Env = d.env()
	return cmd.CombinedOutput()
}
func (d *Driver) startLocked() error {
	if _, err := os.Stat(d.bin()); err != nil {
		return errors.New("mita is not installed")
	}
	if _, err := os.Stat(d.cfg()); err != nil {
		return errors.New("no mita configuration has been applied")
	}
	_ = os.Chmod(d.dir, 0o700)
	cmd := exec.Command(d.bin(), "run")
	cmd.Dir = d.dir
	cmd.Env = d.env()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	go d.logs.Capture(stdout)
	go d.logs.Capture(stderr)
	done := make(chan struct{})
	d.cmd = cmd
	d.done = done
	go func() {
		err := cmd.Wait()
		close(done)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.cmd == cmd {
			d.cmd = nil
			d.state = proto.CoreError
			d.errorMsg = fmt.Sprintf("mita exited: %v", err)
		}
	}()
	for i := 0; i < 30; i++ {
		select {
		case <-done:
			d.cmd = nil
			return errors.New("mita exited during startup")
		case <-time.After(100 * time.Millisecond):
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		out, e := d.cli(ctx, "status")
		cancel()
		if e == nil && strings.Contains(string(out), "RUNNING") {
			d.state = proto.CoreRunning
			d.errorMsg = ""
			// Mita can restore cumulative counters from /var/lib/mita/metrics.pb.
			// Reload our last committed baseline on the first poll of this process.
			d.previous = nil
			return nil
		}
	}
	d.stopLocked()
	d.state = proto.CoreError
	return errors.New("mita failed to reach RUNNING; check core logs")
}
func (d *Driver) stopLocked() {
	if d.cmd != nil {
		cmd := d.cmd
		done := d.done
		d.cmd = nil
		_ = cmd.Process.Kill()
		if done != nil {
			<-done
		}
		d.done = nil
	}
	_ = os.Remove(d.socket())
}
func (d *Driver) ApplyState(_ context.Context, spec proto.DesiredCoreSpec) (proto.ApplyStateResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled || d.state == proto.CoreInstalling {
		return proto.ApplyStateResponse{}, errors.New("mita is not installed")
	}
	userCount := 0
	for _, inbound := range spec.Inbounds {
		userCount += len(inbound.Users)
	}
	if len(spec.Inbounds) == 0 || userCount == 0 {
		d.stopLocked()
		d.hash = ""
		d.state = proto.CoreStopped
		if err := os.MkdirAll(d.dir, 0700); err != nil {
			d.state = proto.CoreError
			d.errorMsg = fmt.Sprintf("prepare Mita config revocation marker: %v", err)
			return proto.ApplyStateResponse{}, errors.New(d.errorMsg)
		}
		if err := os.WriteFile(d.lkgBlock(), []byte("empty"), 0600); err != nil {
			d.state = proto.CoreError
			d.errorMsg = fmt.Sprintf("block stale Mita configuration: %v", err)
			return proto.ApplyStateResponse{}, errors.New(d.errorMsg)
		}
		var removeErr error
		for _, path := range []string{d.cfg(), d.lkg()} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				removeErr = errors.Join(removeErr, fmt.Errorf("remove revoked Mita configuration %s: %w", filepath.Base(path), err))
			}
		}
		if removeErr != nil {
			d.state = proto.CoreError
			d.errorMsg = removeErr.Error()
			return proto.ApplyStateResponse{}, removeErr
		}
		d.hash = "empty"
		d.errorMsg = ""
		return proto.ApplyStateResponse{Applied: true, ConfigHash: "empty"}, nil
	}
	revokeUnsafeRollback := func() {
		// A rejected configuration must not keep serving credentials that were
		// removed from the desired state.
		desiredUsers := map[string]string{}
		desiredPortBindings := make([]map[string]any, 0, len(spec.Inbounds))
		for _, inbound := range spec.Inbounds {
			settings, network, _, _, parseErr := mieru.Parse(inbound.Settings, inbound.StreamSettings, inbound.Port)
			if parseErr == nil {
				binding := map[string]any{"protocol": network}
				if settings.PortRange != "" {
					binding["portRange"] = settings.PortRange
				} else {
					binding["port"] = inbound.Port
				}
				desiredPortBindings = append(desiredPortBindings, binding)
			}
			for _, user := range inbound.Users {
				desiredUsers[user.Email] = user.Password
			}
		}
		desired := struct {
			PortBindings []map[string]any    `json:"portBindings"`
			Users        []map[string]string `json:"users"`
		}{}
		desired.PortBindings = desiredPortBindings
		for name, password := range desiredUsers {
			desired.Users = append(desired.Users, map[string]string{"name": name, "password": password})
		}
		proposed, _ := json.Marshal(desired)
		if old, readErr := os.ReadFile(d.lkg()); readErr == nil && !safeRollback(old, proposed) {
			d.stopLocked()
			_ = os.MkdirAll(d.dir, 0o700)
			_ = os.WriteFile(d.lkgBlock(), []byte("revoked"), 0o600)
			_ = os.Remove(d.lkg())
			_ = os.Remove(d.cfg())
			d.hash = ""
			d.state = proto.CoreError
		}
	}
	for _, inbound := range spec.Inbounds {
		settings, _, _, _, parseErr := mieru.Parse(inbound.Settings, inbound.StreamSettings, inbound.Port)
		if parseErr != nil {
			revokeUnsafeRollback()
			return proto.ApplyStateResponse{}, parseErr
		}
		if len(settings.TrafficPattern) > 0 && string(settings.TrafficPattern) != "null" && !mitaVersionAtLeast(d.version, "3.28.0") {
			revokeUnsafeRollback()
			return proto.ApplyStateResponse{}, fmt.Errorf("Mieru traffic patterns require mita 3.28.0 or newer; installed version is %s", d.version)
		}
	}
	raw, hash, err := RenderConfig(spec)
	if err != nil {
		revokeUnsafeRollback()
		return proto.ApplyStateResponse{}, err
	}
	var tags []string
	for _, inbound := range spec.Inbounds {
		if t := strings.TrimSpace(inbound.Tag); t != "" {
			tags = append(tags, t)
		}
	}
	if d.state == proto.CoreRunning && d.hash == hash {
		// Tags are reporting metadata and are not part of the Mita config hash.
		if err := d.saveInboundTagsLocked(tags); err != nil {
			return proto.ApplyStateResponse{}, err
		}
		return proto.ApplyStateResponse{Applied: true, HotApplied: true, ConfigHash: hash}, nil
	}
	if err = os.MkdirAll(d.dir, 0700); err != nil {
		return proto.ApplyStateResponse{}, err
	}
	if err = os.WriteFile(d.cfg(), raw, 0600); err != nil {
		return proto.ApplyStateResponse{}, err
	}
	d.stopLocked()
	d.state = proto.CoreStopped
	if err = d.startLocked(); err != nil {
		// A rollback must never restore a revoked username or old password.
		if old, e := os.ReadFile(d.lkg()); e == nil && safeRollback(old, raw) {
			_ = os.WriteFile(d.cfg(), old, 0600)
			_ = d.startLocked()
		} else {
			_ = os.WriteFile(d.lkgBlock(), []byte("revoked"), 0600)
			_ = os.Remove(d.lkg())
			_ = os.Remove(d.cfg())
			d.hash = ""
			d.state = proto.CoreError
		}
		d.errorMsg = err.Error()
		return proto.ApplyStateResponse{}, err
	}
	if err = os.WriteFile(d.lkg(), raw, 0600); err != nil {
		return proto.ApplyStateResponse{}, err
	}
	if err := d.saveInboundTagsLocked(tags); err != nil {
		return proto.ApplyStateResponse{}, err
	}
	if err = os.Remove(d.lkgBlock()); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.errorMsg = fmt.Sprintf("clear Mita last-known-good block: %v", err)
		return proto.ApplyStateResponse{}, errors.New(d.errorMsg)
	}
	d.hash = hash
	return proto.ApplyStateResponse{Applied: true, ConfigHash: hash}, nil
}
func safeRollback(old, desired []byte) bool {
	var a, b struct {
		PortBindings []map[string]any `json:"portBindings"`
		Users        []struct {
			Name     string `json:"name"`
			Password string `json:"password"`
		} `json:"users"`
	}
	if json.Unmarshal(old, &a) != nil || json.Unmarshal(desired, &b) != nil {
		return false
	}
	for _, binding := range a.PortBindings {
		if !containsPortBinding(b.PortBindings, binding) {
			return false
		}
	}
	allowed := map[string]string{}
	for _, u := range b.Users {
		allowed[u.Name] = u.Password
	}
	for _, u := range a.Users {
		pw, ok := allowed[u.Name]
		if !ok || pw != u.Password {
			return false
		}
	}
	return true
}

func containsPortBinding(bindings []map[string]any, target map[string]any) bool {
	targetJSON, err := json.Marshal(target)
	if err != nil {
		return false
	}
	for _, binding := range bindings {
		bindingJSON, err := json.Marshal(binding)
		if err == nil && bytes.Equal(bindingJSON, targetJSON) {
			return true
		}
	}
	return false
}

func (d *Driver) RestoreLKG(context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return nil
	}
	if _, err := os.Stat(d.lkgBlock()); err == nil {
		d.hash = "empty"
		d.state = proto.CoreStopped
		d.errorMsg = ""
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err := os.ReadFile(d.lkg())
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = os.WriteFile(d.cfg(), raw, 0600); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	d.hash = hex.EncodeToString(sum[:16])
	return d.startLocked()
}
func parseMetrics(raw []byte) (map[string]proto.TrafficCounter, error) {
	start := strings.IndexByte(string(raw), '{')
	if start < 0 {
		return nil, errors.New("mita metrics did not contain JSON")
	}
	var groups map[string]json.RawMessage
	if err := json.Unmarshal(raw[start:], &groups); err != nil {
		return nil, err
	}
	out := map[string]proto.TrafficCounter{}
	type counters struct {
		UploadBytes   int64 `json:"UploadBytes"`
		DownloadBytes int64 `json:"DownloadBytes"`
	}
	if data, ok := groups["users"]; ok {
		var users map[string]counters
		if err := json.Unmarshal(data, &users); err != nil {
			return nil, fmt.Errorf("invalid mita user metrics: %w", err)
		}
		for name, c := range users {
			out[name] = proto.TrafficCounter{Up: c.UploadBytes, Down: c.DownloadBytes}
		}
	}
	// Earlier releases expose the same counters in per-user groups.
	for group, data := range groups {
		if strings.HasPrefix(group, "user - ") {
			var c counters
			if err := json.Unmarshal(data, &c); err != nil {
				return nil, fmt.Errorf("invalid mita user metrics: %w", err)
			}
			out[strings.TrimPrefix(group, "user - ")] = proto.TrafficCounter{Up: c.UploadBytes, Down: c.DownloadBytes}
		}
	}
	return out, nil
}

func mitaVersionAtLeast(current, minimum string) bool {
	parse := func(value string) ([3]int, bool) {
		var parts [3]int
		value = strings.TrimPrefix(strings.TrimPrefix(value, "v"), "V")
		match := versionRE.FindString(value)
		if match == "" {
			return parts, false
		}
		match = strings.SplitN(match, "-", 2)[0]
		match = strings.SplitN(match, "+", 2)[0]
		fields := strings.Split(match, ".")
		if len(fields) != len(parts) {
			return parts, false
		}
		for i, field := range fields {
			n, err := strconv.Atoi(field)
			if err != nil {
				return parts, false
			}
			parts[i] = n
		}
		return parts, true
	}
	got, ok := parse(current)
	if !ok {
		return false
	}
	want, ok := parse(minimum)
	if !ok {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i]
		}
	}
	return true
}

func (d *Driver) CollectTraffic(ctx context.Context) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	d.mu.Lock()
	running := d.state == proto.CoreRunning
	process := d.cmd
	bin := d.bin()
	dir := d.dir
	env := d.env()
	d.mu.Unlock()
	if !running {
		return nil, nil, nil
	}

	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(qctx, bin, "get", "metrics")
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, nil, fmt.Errorf("mita metrics: %w: %s", err, out)
	}
	current, err := parseMetrics(out)
	if err != nil {
		return nil, nil, err
	}
	return d.recordTraffic(process, current)
}

func (d *Driver) recordTraffic(process *exec.Cmd, current map[string]proto.TrafficCounter) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	// The CLI runs without the lock. A restart can leave us RUNNING again.
	if d.state != proto.CoreRunning || d.cmd != process {
		return nil, nil, nil
	}
	previous := d.previous
	if previous == nil {
		b, readErr := os.ReadFile(d.metricsSnapshotPath())
		if readErr == nil {
			if err := json.Unmarshal(b, &previous); err != nil || previous == nil {
				return nil, nil, errors.New("invalid persisted mita metrics snapshot")
			}
		} else if !os.IsNotExist(readErr) {
			return nil, nil, fmt.Errorf("read mita metrics snapshot: %w", readErr)
		}
	}
	delta := trafficDelta(previous, current, d.previous == nil)
	// A partial response must not erase a user's baseline and replay their
	// lifetime total when they next appear. Only update memory after the write.
	for name, counter := range previous {
		if _, ok := current[name]; !ok {
			current[name] = counter
		}
	}
	b, err := json.Marshal(current)
	if err != nil {
		return nil, nil, err
	}
	if err = writeMetricsSnapshot(d.dir, b); err != nil {
		return nil, nil, err
	}
	d.previous = current

	var inboundDelta map[string]proto.TrafficCounter
	if len(d.inboundTags) > 0 && len(delta) > 0 {
		var totalUp, totalDown int64
		for _, c := range delta {
			totalUp += c.Up
			totalDown += c.Down
		}
		if totalUp > 0 || totalDown > 0 {
			inboundDelta = map[string]proto.TrafficCounter{
				d.inboundTags[0]: {Up: totalUp, Down: totalDown},
			}
		}
	}
	return delta, inboundDelta, nil
}

func writeMetricsSnapshot(dir string, raw []byte) error {
	return writeSnapshot(filepath.Join(dir, "metrics-snapshot.json"), raw)
}

func writeSnapshot(path string, raw []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".snapshot-*")
	if err != nil {
		return err
	}
	defer func() {
		_ = os.Remove(file.Name())
	}()
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(raw)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func trafficDelta(previous, current map[string]proto.TrafficCounter, firstPoll bool) map[string]proto.TrafficCounter {
	delta := map[string]proto.TrafficCounter{}
	for name, v := range current {
		prev, known := previous[name]
		if firstPoll && !known {
			// Without a baseline, restored history is indistinguishable from new traffic.
			continue
		}
		// A decrease can mean Mita restored an older checkpoint, not a reset
		// to zero. Rebase only that direction without billing the restored total.
		up, down := max(0, v.Up-prev.Up), max(0, v.Down-prev.Down)
		if up > 0 || down > 0 {
			delta[name] = proto.TrafficCounter{Up: up, Down: down}
		}
	}
	return delta
}
