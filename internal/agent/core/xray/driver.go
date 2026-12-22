package xray

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

var (
	userStatRe    = regexp.MustCompile(`^user>>>(.+)>>>traffic>>>(uplink|downlink)$`)
	inboundStatRe = regexp.MustCompile(`^inbound>>>(.+)>>>traffic>>>(uplink|downlink)$`)
)

type Driver struct {
	mu          sync.Mutex
	baseDir     string
	state       proto.CoreState
	version     string
	errorMsg    string
	progressPct int
	configHash  string
	apiPort     int
	cmd         *exec.Cmd
	stopCh      chan struct{}
	done        chan struct{}
	logs        *core.RingLog
	h2cClient   *http.Client
	httpClient  *http.Client
}

func newXrayH2CClient() *http.Client {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return &http.Client{
		Timeout: 4 * time.Second,
		Transport: &http.Transport{
			Protocols: p,
		},
	}
}

func NewDriver(dataDir string) *Driver {
	d := &Driver{
		baseDir:    filepath.Join(dataDir, "cores", "xray"),
		state:      proto.CoreUninstalled,
		logs:       core.NewRingLog(500),
		h2cClient:  newXrayH2CClient(),
		httpClient: netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true),
	}
	d.refreshInstalledVersion()
	return d
}

// SetHTTPClientForTest overrides the archive download HTTP client in tests.
func (d *Driver) SetHTTPClientForTest(client *http.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.httpClient = client
}

func (d *Driver) Type() proto.CoreType { return proto.CoreXray }

func (d *Driver) binaryPath() string {
	name := "xray"
	if runtime.GOOS == "windows" {
		name = "xray.exe"
	}
	return filepath.Join(d.baseDir, name)
}

func (d *Driver) configPath() string    { return filepath.Join(d.baseDir, "config.json") }
func (d *Driver) lkgConfigPath() string { return filepath.Join(d.baseDir, "config.lkg.json") }
func (d *Driver) lkgBlockPath() string  { return filepath.Join(d.baseDir, "config.lkg.blocked") }
func (d *Driver) managedCertDir() string {
	return filepath.Join(filepath.Dir(filepath.Dir(d.baseDir)), "certificates")
}

func (d *Driver) refreshInstalledVersion() {
	bin := d.binaryPath()
	if st, err := os.Stat(bin); err != nil || st.IsDir() {
		d.state = proto.CoreUninstalled
		d.version = ""
		return
	}
	ver := probeVersion(bin)
	d.version = ver
	if d.state == proto.CoreUninstalled {
		d.state = proto.CoreStopped
	}
}

func probeVersion(bin string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").CombinedOutput()
	if err != nil {
		return "unknown"
	}
	fields := strings.Fields(string(out))
	for i, f := range fields {
		if strings.EqualFold(f, "Xray") && i+1 < len(fields) {
			return "v" + strings.TrimPrefix(fields[i+1], "v")
		}
	}
	return "unknown"
}

func (d *Driver) Status() proto.CoreStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	installed := d.state != proto.CoreUninstalled && d.state != proto.CoreInstalling
	return proto.CoreStatus{
		CoreType:    proto.CoreXray,
		Installed:   installed,
		Version:     d.version,
		State:       d.state,
		ErrorMsg:    d.errorMsg,
		ProgressPct: d.progressPct,
		ConfigHash:  d.configHash,
	}
}

func (d *Driver) RecentLogs(lines int) []string {
	return d.logs.Tail(lines)
}

func (d *Driver) Install(ctx context.Context, req proto.InstallCoreRequest) error {
	d.mu.Lock()
	if d.state == proto.CoreInstalling {
		d.mu.Unlock()
		return errors.New("xray installation already in progress")
	}
	wasRunning := d.state == proto.CoreRunning
	prevState := d.state
	oldVersion := d.version
	d.state = proto.CoreInstalling
	d.errorMsg = ""
	d.progressPct = 5
	d.mu.Unlock()

	fail := func(err error) error {
		d.mu.Lock()
		if prevState == proto.CoreUninstalled {
			d.state = proto.CoreUninstalled
		} else {
			d.state = proto.CoreError
		}
		d.errorMsg = err.Error()
		d.progressPct = 0
		d.mu.Unlock()
		return err
	}
	expectedSHA256, err := normalizeSHA256(req.SHA256)
	if err != nil {
		return fail(fmt.Errorf("invalid xray SHA-256: %w", err))
	}

	if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
		return fail(err)
	}
	_ = os.Chmod(d.baseDir, 0o700)

	tmpZipFile, err := os.CreateTemp(d.baseDir, "xray-download-*.zip")
	if err != nil {
		return fail(err)
	}
	tmpZip := tmpZipFile.Name()
	_ = tmpZipFile.Close()
	defer os.Remove(tmpZip)

	if err := d.downloadArchive(ctx, req.ArchiveURL, tmpZip, expectedSHA256); err != nil {
		return fail(err)
	}

	stagingDir, err := os.MkdirTemp(d.baseDir, "staging-*")
	if err != nil {
		return fail(err)
	}
	_ = os.Chmod(stagingDir, 0o700)
	defer os.RemoveAll(stagingDir)

	if err := extractZip(tmpZip, stagingDir); err != nil {
		return fail(err)
	}

	binName := filepath.Base(d.binaryPath())
	stagedBin := filepath.Join(stagingDir, binName)
	if err := os.Chmod(stagedBin, 0o755); err != nil {
		return fail(fmt.Errorf("missing %s in archive: %w", binName, err))
	}
	ver := probeVersion(stagedBin)
	if ver == "unknown" {
		return fail(errors.New("downloaded xray binary failed smoke test"))
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	backup := filepath.Join(d.baseDir, binName+".previous")
	_ = os.Remove(backup)
	hasBackup := false
	if _, statErr := os.Stat(d.binaryPath()); statErr == nil {
		if linkErr := os.Link(d.binaryPath(), backup); linkErr != nil {
			d.state = prevState
			d.errorMsg = fmt.Sprintf("backup existing xray: %v", linkErr)
			d.progressPct = 0
			return errors.New(d.errorMsg)
		}
		hasBackup = true
		defer os.Remove(backup)
	} else if !os.IsNotExist(statErr) {
		d.state = prevState
		d.errorMsg = statErr.Error()
		d.progressPct = 0
		return statErr
	}

	if wasRunning {
		d.stopLocked()
	}

	for _, asset := range []string{binName, "geoip.dat", "geosite.dat"} {
		src := filepath.Join(stagingDir, asset)
		if _, err := os.Stat(src); err == nil {
			dst := filepath.Join(d.baseDir, asset)
			_ = os.Remove(dst)
			if err := os.Rename(src, dst); err != nil {
				if asset == binName && hasBackup {
					_ = os.Rename(backup, d.binaryPath())
					if wasRunning {
						_ = d.startLocked()
					}
				}
				return fmt.Errorf("install %s: %w", asset, err)
			}
		}
	}

	d.version = ver
	d.progressPct = 100
	d.errorMsg = ""
	d.state = proto.CoreStopped

	if wasRunning {
		if _, err := os.Stat(d.configPath()); err == nil {
			if err := d.startLocked(); err != nil {
				upgradeErr := err
				if hasBackup {
					if restoreErr := os.Rename(backup, d.binaryPath()); restoreErr != nil {
						return errors.Join(upgradeErr, fmt.Errorf("restore previous binary: %w", restoreErr))
					}
					d.version = oldVersion
					if restoreErr := d.startLocked(); restoreErr != nil {
						return errors.Join(upgradeErr, fmt.Errorf("restart previous binary: %w", restoreErr))
					}
				}
				d.state = proto.CoreError
				d.errorMsg = upgradeErr.Error()
				return upgradeErr
			}
		}
	}
	return nil
}

func (d *Driver) downloadArchive(ctx context.Context, url, dest, expectedSHA256 string) error {
	expectedSHA256, err := normalizeSHA256(expectedSHA256)
	if err != nil {
		return fmt.Errorf("invalid xray SHA-256: %w", err)
	}
	if _, err := netutil.ValidateHTTPURL(url, true); err != nil {
		return fmt.Errorf("invalid xray download URL: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	d.mu.Lock()
	client := d.httpClient
	d.mu.Unlock()
	if client == nil {
		client = netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true)
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download archive HTTP %d", resp.StatusCode)
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()

	hasher := sha256.New()
	total := resp.ContentLength
	const maxArchiveSize = 256 << 20
	if total > maxArchiveSize {
		return errors.New("xray archive too large")
	}
	reader := io.LimitReader(resp.Body, maxArchiveSize+1)
	var written int64
	buf := make([]byte, 64*1024)

	for {
		n, rerr := reader.Read(buf)
		if n > 0 {
			if written+int64(n) > maxArchiveSize {
				return errors.New("xray archive too large")
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			hasher.Write(buf[:n])
			written += int64(n)
			if total > 0 {
				pct := 10 + int(float64(written)/float64(total)*80)
				d.mu.Lock()
				d.progressPct = pct
				d.mu.Unlock()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}

	got := hex.EncodeToString(hasher.Sum(nil))
	if got != expectedSHA256 {
		return fmt.Errorf("sha256 mismatch: got %s, want %s", got, expectedSHA256)
	}
	return nil
}

func normalizeSHA256(value string) (string, error) {
	value = strings.TrimSpace(value)
	if len(value) != sha256.Size*2 {
		return "", errors.New("must be 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(value); err != nil {
		return "", errors.New("must be 64 hexadecimal characters")
	}
	return strings.ToLower(value), nil
}

func extractZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	const (
		maxZipEntries    = 1024
		maxZipFileBytes  = 256 << 20
		maxZipTotalBytes = 512 << 20
	)
	if len(zr.File) > maxZipEntries {
		return fmt.Errorf("zip archive contains too many entries (%d > %d)", len(zr.File), maxZipEntries)
	}

	binName := "xray"
	if runtime.GOOS == "windows" {
		binName = "xray.exe"
	}
	allowed := map[string]os.FileMode{
		binName:       0o755,
		"geoip.dat":   0o644,
		"geosite.dat": 0o644,
	}
	seen := make(map[string]bool, len(allowed))
	var totalWritten int64

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		mode, ok := allowed[base]
		if !ok {
			continue
		}
		if !f.Mode().IsRegular() {
			return fmt.Errorf("zip entry %q is not a regular file", base)
		}
		if seen[base] {
			return fmt.Errorf("duplicate zip entry %q", base)
		}
		seen[base] = true
		if f.UncompressedSize64 > maxZipFileBytes {
			return fmt.Errorf("zip entry %q exceeds maximum allowed size", base)
		}

		target := filepath.Join(destDir, base)
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			rc.Close()
			return err
		}
		written, copyErr := io.Copy(out, io.LimitReader(rc, maxZipFileBytes+1))
		closeErr := out.Close()
		rc.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if written > maxZipFileBytes {
			return fmt.Errorf("zip entry %q exceeds maximum allowed size", base)
		}
		totalWritten += written
		if totalWritten > maxZipTotalBytes {
			return errors.New("extracted xray archive exceeds total size limit")
		}
	}
	return nil
}

func (d *Driver) Uninstall(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	if err := os.RemoveAll(d.baseDir); err != nil {
		return err
	}
	d.state = proto.CoreUninstalled
	d.version = ""
	d.errorMsg = ""
	d.configHash = ""
	d.progressPct = 0
	return nil
}

func (d *Driver) Start(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return errors.New("xray is not installed")
	}
	if d.state == proto.CoreRunning {
		return nil
	}
	return d.startLocked()
}

func (d *Driver) Stop(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	if d.state != proto.CoreUninstalled {
		d.state = proto.CoreStopped
	}
	return nil
}

func (d *Driver) Restart(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return errors.New("xray is not installed")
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

func (d *Driver) ApplyState(ctx context.Context, spec proto.DesiredCoreSpec) (proto.ApplyStateResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.state == proto.CoreUninstalled || d.state == proto.CoreInstalling {
		return proto.ApplyStateResponse{}, errors.New("xray core is not installed on this node")
	}

	activeCount := 0
	for _, ib := range spec.Inbounds {
		if !skipInbound(ib) {
			activeCount++
		}
	}
	if activeCount == 0 {
		d.stopLocked()
		d.state = proto.CoreStopped
		if err := os.WriteFile(d.lkgBlockPath(), []byte("empty"), 0o600); err != nil {
			d.errorMsg = fmt.Sprintf("block stale xray configuration: %v", err)
			return proto.ApplyStateResponse{}, err
		}
		for _, path := range []string{d.configPath(), d.lkgConfigPath()} {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				d.errorMsg = fmt.Sprintf("remove revoked xray configuration: %v", err)
				return proto.ApplyStateResponse{}, err
			}
		}
		d.configHash = "empty"
		d.state = proto.CoreStopped
		d.errorMsg = ""
		return proto.ApplyStateResponse{Applied: true, ConfigHash: "empty"}, nil
	}

	if d.apiPort == 0 {
		port, err := pickFreeLocalPort()
		if err != nil {
			return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, nil, err)
		}
		d.apiPort = port
	}

	managedCertDir := d.managedCertDir()
	rawCfg, hash, err := RenderConfigWithCertificateDir(spec, d.apiPort, managedCertDir)
	if err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, nil, err)
	}

	if d.state == proto.CoreRunning && d.configHash == hash {
		return proto.ApplyStateResponse{Applied: true, HotApplied: true, ConfigHash: hash}, nil
	}

	if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}
	_ = os.Chmod(d.baseDir, 0o700)
	testCfgPath := filepath.Join(d.baseDir, "config.candidate.json")
	if err := os.WriteFile(testCfgPath, rawCfg, 0o600); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}
	defer os.Remove(testCfgPath)

	if err := d.preflightTest(ctx, testCfgPath); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("xray config test failed: %w", err))
	}

	previousLKG, lkgErr := os.ReadFile(d.lkgConfigPath())
	if lkgErr != nil && !errors.Is(lkgErr, os.ErrNotExist) {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("read previous xray last-known-good config: %w", lkgErr))
	}
	d.stopLocked()
	d.state = proto.CoreStopped
	if err := os.WriteFile(d.lkgBlockPath(), []byte(configDigest(rawCfg)), 0o600); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("block stale xray config: %w", err))
	}

	if err := os.WriteFile(d.configPath(), rawCfg, 0o600); err != nil {
		d.errorMsg = err.Error()
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}

	if err := d.startLocked(); err != nil {
		if bytes.Equal(previousLKG, rawCfg) {
			if writeErr := os.WriteFile(d.configPath(), previousLKG, 0o600); writeErr == nil {
				_ = d.startLocked()
			}
		} else if lkgErr == nil {
			if removeErr := os.Remove(d.lkgConfigPath()); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
				d.errorMsg = fmt.Sprintf("%v; remove stale xray last-known-good config: %v", err, removeErr)
				return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
			}
		}
		d.errorMsg = err.Error()
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}

	if err := os.WriteFile(d.lkgConfigPath(), rawCfg, 0o600); err != nil {
		d.errorMsg = fmt.Sprintf("persist xray last-known-good config: %v", err)
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
	}
	if err := os.Remove(d.lkgBlockPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.errorMsg = fmt.Sprintf("clear xray last-known-good block: %v", err)
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
	}
	d.configHash = hash
	d.errorMsg = ""
	return proto.ApplyStateResponse{Applied: true, ConfigHash: hash}, nil
}

// If applying any non-empty desired state fails, do not leave a process or LKG
// that serves credentials removed from the desired state.
func (d *Driver) protectCredentialRollback(spec proto.DesiredCoreSpec, candidate []byte, cause error) error {
	allowed := func(old []byte) bool {
		if len(candidate) != 0 {
			return safeCredentialRollback(old, candidate)
		}
		return safeCredentialRollbackForSpec(old, spec, d.managedCertDir())
	}
	unsafe := false
	foundConfig := false
	for _, path := range []string{d.configPath(), d.lkgConfigPath()} {
		old, err := os.ReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		foundConfig = true
		if err != nil || !allowed(old) {
			unsafe = true
			break
		}
	}
	if !foundConfig && d.state == proto.CoreRunning {
		unsafe = true
	}
	if !unsafe {
		return cause
	}

	d.stopLocked()
	d.state = proto.CoreError
	d.configHash = ""
	d.errorMsg = fmt.Sprintf("%v; stopped to revoke stale credentials", cause)
	if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
		d.errorMsg = fmt.Sprintf("%s; prepare stale-config block: %v", d.errorMsg, err)
		return errors.New(d.errorMsg)
	}
	if err := os.WriteFile(d.lkgBlockPath(), []byte("revoked"), 0o600); err != nil {
		d.errorMsg = fmt.Sprintf("%s; block stale config: %v", d.errorMsg, err)
		return errors.New(d.errorMsg)
	}
	return errors.New(d.errorMsg)
}

func safeCredentialRollbackForSpec(old []byte, spec proto.DesiredCoreSpec, managedCertDirs ...string) bool {
	candidate := FullConfig{Inbounds: make([]map[string]any, 0, len(spec.Inbounds))}
	for _, inbound := range spec.Inbounds {
		if skipInbound(inbound) {
			continue
		}
		rendered, err := renderInbound(inbound, managedCertDirs...)
		if err != nil {
			return false
		}
		candidate.Inbounds = append(candidate.Inbounds, rendered)
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return false
	}
	return safeCredentialRollback(old, raw)
}

func (d *Driver) RestoreLKG(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return nil
	}
	block, err := os.ReadFile(d.lkgBlockPath())
	if err == nil {
		if string(block) == "empty" {
			return nil
		}
		if string(block) == "revoked" {
			return nil
		}
		raw, readErr := os.ReadFile(d.lkgConfigPath())
		if errors.Is(readErr, os.ErrNotExist) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		if string(block) != configDigest(raw) {
			return nil
		}
		return d.restoreConfigLocked(raw)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(d.lkgConfigPath()); err != nil {
		return nil
	}
	raw, err := os.ReadFile(d.lkgConfigPath())
	if err != nil {
		return err
	}
	return d.restoreConfigLocked(raw)
}

func (d *Driver) restoreConfigLocked(raw []byte) error {
	var cfg FullConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return fmt.Errorf("parse xray last-known-good config: %w", err)
	}
	for _, inbound := range cfg.Inbounds {
		if inbound["tag"] != "mcui-api" {
			continue
		}
		port, ok := inbound["port"].(float64)
		if !ok || port < 1 || port > 65535 || port != float64(int(port)) {
			return errors.New("invalid xray API port in last-known-good config")
		}
		d.apiPort = int(port)
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", d.apiPort))
		if err != nil {
			d.apiPort, err = pickFreeLocalPort()
			if err != nil {
				return err
			}
			inbound["port"] = d.apiPort
			raw, err = json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return err
			}
			if err := os.WriteFile(d.lkgConfigPath(), raw, 0o600); err != nil {
				return err
			}
			// A matching block means this LKG was committed before a crash.
			if _, err := os.Stat(d.lkgBlockPath()); err == nil {
				if err := os.WriteFile(d.lkgBlockPath(), []byte(configDigest(raw)), 0o600); err != nil {
					return err
				}
			}
		} else {
			_ = listener.Close()
		}
		break
	}
	if d.apiPort == 0 {
		return errors.New("missing xray API port in last-known-good config")
	}
	if err := os.WriteFile(d.configPath(), raw, 0o600); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	d.configHash = hex.EncodeToString(sum[:16])
	return d.startLocked()
}

// Keeping the old process is safe only if every old inbound and credential
// remains allowed by the candidate. In particular, removed SS2022 single-user
// inbounds and changed server passwords must also be withdrawn.
func jsonValueEqual(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if reflect.DeepEqual(a, b) {
		return true
	}
	aj, aerr := json.Marshal(a)
	bj, berr := json.Marshal(b)
	return aerr == nil && berr == nil && bytes.Equal(aj, bj)
}

func safeCredentialRollback(old, desired []byte) bool {
	var a, b FullConfig
	if json.Unmarshal(old, &a) != nil || json.Unmarshal(desired, &b) != nil {
		return false
	}
	for _, previous := range a.Inbounds {
		if previous["tag"] == "mcui-api" {
			continue
		}
		matched := false
		for _, next := range b.Inbounds {
			if !jsonValueEqual(previous["tag"], next["tag"]) ||
				!jsonValueEqual(previous["protocol"], next["protocol"]) ||
				!jsonValueEqual(previous["port"], next["port"]) ||
				!jsonValueEqual(previous["listen"], next["listen"]) {
				continue
			}
			oldSettings, okA := previous["settings"].(map[string]any)
			newSettings, okB := next["settings"].(map[string]any)
			if !okA || !okB ||
				!jsonValueEqual(oldSettings["password"], newSettings["password"]) ||
				!jsonValueEqual(oldSettings["method"], newSettings["method"]) {
				return false
			}
			// Guard against rolling back REALITY keypair or shortIds revocations.
			oldStream, _ := previous["streamSettings"].(map[string]any)
			newStream, _ := next["streamSettings"].(map[string]any)
			oldReality, _ := oldStream["realitySettings"].(map[string]any)
			newReality, _ := newStream["realitySettings"].(map[string]any)
			if oldReality != nil {
				if newReality == nil ||
					!jsonValueEqual(oldReality["privateKey"], newReality["privateKey"]) ||
					!jsonValueEqual(oldReality["shortIds"], newReality["shortIds"]) ||
					!jsonValueEqual(oldReality["shortId"], newReality["shortId"]) {
					return false
				}
			}
			clientKey := "clients"
			if previous["protocol"] == "socks" {
				if oldSettings["auth"] != "password" || newSettings["auth"] != "password" {
					return false
				}
				clientKey = "accounts"
			}
			oldClients, _ := oldSettings[clientKey].([]any)
			newClients, _ := newSettings[clientKey].([]any)
			for _, client := range oldClients {
				found := false
				oldJSON, _ := json.Marshal(client)
				for _, candidate := range newClients {
					newJSON, _ := json.Marshal(candidate)
					if bytes.Equal(oldJSON, newJSON) {
						found = true
						break
					}
				}
				if !found {
					return false
				}
			}
			matched = true
			break
		}
		if !matched {
			return false
		}
	}
	return true
}

func (d *Driver) preflightTest(ctx context.Context, cfgPath string) error {
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, d.binaryPath(), "run", "-test", "-config", cfgPath)
	cmd.Dir = d.baseDir
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+d.baseDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (d *Driver) startLocked() error {
	if err := d.checkLKGBlock(); err != nil {
		return err
	}
	if _, err := os.Stat(d.configPath()); err != nil {
		return errors.New("no xray configuration has been applied yet")
	}
	cmd := exec.Command(d.binaryPath(), "run", "-config", d.configPath())
	cmd.Dir = d.baseDir
	cmd.Env = append(os.Environ(), "XRAY_LOCATION_ASSET="+d.baseDir)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		d.state = proto.CoreError
		d.errorMsg = err.Error()
		return err
	}

	go d.logs.Capture(stdout)
	go d.logs.Capture(stderr)

	stopCh := make(chan struct{})
	done := make(chan struct{})
	exitedCh := make(chan error, 1)
	d.cmd = cmd
	d.stopCh = stopCh
	d.done = done

	go func() {
		waitErr := cmd.Wait()
		close(done)
		exitedCh <- waitErr
		d.mu.Lock()
		defer d.mu.Unlock()
		select {
		case <-stopCh:
			return
		default:
			if d.cmd == cmd {
				d.cmd = nil
				d.done = nil
				d.state = proto.CoreError
				if waitErr != nil {
					d.errorMsg = waitErr.Error()
				} else {
					d.errorMsg = "xray exited unexpectedly"
				}
			}
		}
	}()

	select {
	case err := <-exitedCh:
		close(stopCh)
		d.stopCh = nil
		d.cmd = nil
		d.done = nil
		d.state = proto.CoreError
		if err != nil {
			return fmt.Errorf("xray exited on startup: %w", err)
		}
		return errors.New("xray exited immediately")
	case <-time.After(350 * time.Millisecond):
		d.state = proto.CoreRunning
		d.errorMsg = ""
		return nil
	}
}

func (d *Driver) checkLKGBlock() error {
	block, err := os.ReadFile(d.lkgBlockPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(d.configPath())
	if err != nil {
		return errors.New("xray start blocked until the synchronized configuration is installed")
	}
	if string(block) != configDigest(raw) {
		return errors.New("xray start blocked until the synchronized configuration is installed")
	}
	return nil
}

func configDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (d *Driver) stopLocked() {
	if d.stopCh != nil {
		close(d.stopCh)
		d.stopCh = nil
	}
	if d.cmd != nil {
		cmd := d.cmd
		done := d.done
		d.cmd = nil
		d.done = nil
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		if done != nil {
			<-done
		}
	}
}

// UsesCertificate reports whether the active xray config references certID.
func (d *Driver) UsesCertificate(certID string) bool {
	if strings.TrimSpace(certID) == "" {
		return false
	}
	raw, err := os.ReadFile(d.configPath())
	if err != nil {
		return false
	}
	return strings.Contains(string(raw), certID)
}

func (d *Driver) CollectTraffic(ctx context.Context) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	d.mu.Lock()
	running := d.state == proto.CoreRunning
	apiPort := d.apiPort
	bin := d.binaryPath()
	h2c := d.h2cClient
	d.mu.Unlock()

	if !running || apiPort <= 0 {
		return nil, nil, nil
	}

	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if h2c != nil {
		if users, inbounds, err := queryXrayAPIStatsGRPC(qctx, h2c, apiPort); err == nil {
			return users, inbounds, nil
		}
	}
	serverAddr := fmt.Sprintf("127.0.0.1:%d", apiPort)
	out, err := exec.CommandContext(qctx, bin, "api", "statsquery", "--server="+serverAddr, "-reset").Output()
	if err != nil {
		return nil, nil, err
	}

	return parseStatsQueryOutput(out)
}

func queryXrayAPIStatsGRPC(ctx context.Context, client *http.Client, port int) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	// QueryStatsRequest{reset: true} -> field 2, varint 1 -> 0x10 0x01
	reqFrame := []byte{0, 0, 0, 0, 2, 0x10, 0x01}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/xray.app.stats.command.StatsService/QueryStats", port)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(reqFrame))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/grpc")
	req.Header.Set("TE", "trailers")

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("xray gRPC HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, nil, err
	}
	if status := resp.Trailer.Get("Grpc-Status"); status != "" && status != "0" {
		return nil, nil, fmt.Errorf("xray grpc status %s: %s", status, resp.Trailer.Get("Grpc-Message"))
	}
	if status := resp.Header.Get("Grpc-Status"); status != "" && status != "0" {
		return nil, nil, fmt.Errorf("xray grpc status %s: %s", status, resp.Header.Get("Grpc-Message"))
	}
	if len(body) == 0 {
		return map[string]proto.TrafficCounter{}, map[string]proto.TrafficCounter{}, nil
	}
	if len(body) < 5 || body[0] != 0 {
		return nil, nil, errors.New("invalid xray gRPC response frame")
	}
	n := binary.BigEndian.Uint32(body[1:5])
	if int(n) > len(body)-5 {
		return nil, nil, errors.New("truncated xray gRPC payload")
	}
	return parseXrayQueryStatsProtobuf(body[5 : 5+n])
}

func parseXrayQueryStatsProtobuf(payload []byte) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	users := make(map[string]proto.TrafficCounter)
	inbounds := make(map[string]proto.TrafficCounter)
	i := 0
	for i < len(payload) {
		v, n := binary.Uvarint(payload[i:])
		if n <= 0 {
			return nil, nil, errors.New("invalid protobuf tag")
		}
		i += n
		tag, wire := int(v>>3), int(v&0x7)
		if tag == 1 && wire == 2 {
			l, m := binary.Uvarint(payload[i:])
			if m <= 0 || l > uint64(len(payload)-i-m) {
				return nil, nil, errors.New("invalid Stat bytes")
			}
			msg := payload[i+m : i+m+int(l)]
			i += m + int(l)
			name, val, err := parseXrayStatProtobuf(msg)
			if err != nil {
				return nil, nil, err
			}
			if val <= 0 || name == "" {
				continue
			}
			if match := userStatRe.FindStringSubmatch(name); len(match) == 3 {
				c := users[match[1]]
				if match[2] == "uplink" {
					c.Up += val
				} else {
					c.Down += val
				}
				users[match[1]] = c
			} else if match := inboundStatRe.FindStringSubmatch(name); len(match) == 3 && match[1] != "mcui-api" {
				c := inbounds[match[1]]
				if match[2] == "uplink" {
					c.Up += val
				} else {
					c.Down += val
				}
				inbounds[match[1]] = c
			}
		} else {
			skip, err := skipXrayProtobufField(payload[i:], wire)
			if err != nil {
				return nil, nil, err
			}
			i += skip
		}
	}
	return users, inbounds, nil
}

func parseXrayStatProtobuf(msg []byte) (string, int64, error) {
	var name string
	var val int64
	i := 0
	for i < len(msg) {
		v, n := binary.Uvarint(msg[i:])
		if n <= 0 {
			return "", 0, errors.New("invalid Stat tag")
		}
		i += n
		tag, wire := int(v>>3), int(v&0x7)
		switch {
		case tag == 1 && wire == 2:
			l, m := binary.Uvarint(msg[i:])
			if m <= 0 || l > uint64(len(msg)-i-m) {
				return "", 0, errors.New("invalid Stat.name")
			}
			name = string(msg[i+m : i+m+int(l)])
			i += m + int(l)
		case tag == 2 && wire == 0:
			uv, m := binary.Uvarint(msg[i:])
			if m <= 0 {
				return "", 0, errors.New("invalid Stat.value")
			}
			val = int64(uv)
			i += m
		default:
			skip, err := skipXrayProtobufField(msg[i:], wire)
			if err != nil {
				return "", 0, err
			}
			i += skip
		}
	}
	return name, val, nil
}

func skipXrayProtobufField(b []byte, wire int) (int, error) {
	switch wire {
	case 0:
		_, n := binary.Uvarint(b)
		if n <= 0 {
			return 0, errors.New("invalid varint")
		}
		return n, nil
	case 1:
		if len(b) < 8 {
			return 0, errors.New("truncated 64-bit field")
		}
		return 8, nil
	case 2:
		l, n := binary.Uvarint(b)
		if n <= 0 || l > uint64(len(b)-n) {
			return 0, errors.New("invalid length-delimited field")
		}
		return n + int(l), nil
	case 5:
		if len(b) < 4 {
			return 0, errors.New("truncated 32-bit field")
		}
		return 4, nil
	default:
		return 0, fmt.Errorf("unsupported protobuf wire type %d", wire)
	}
}

type xrayStatsResponse struct {
	Stat []struct {
		Name  string     `json:"name"`
		Value jsonNumber `json:"value"`
	} `json:"stat"`
}

type jsonNumber int64

func (n *jsonNumber) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" {
		*n = 0
		return nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*n = jsonNumber(v)
	return nil
}

func parseStatsQueryOutput(raw []byte) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	users := make(map[string]proto.TrafficCounter)
	inbounds := make(map[string]proto.TrafficCounter)
	if len(strings.TrimSpace(string(raw))) == 0 {
		return users, inbounds, nil
	}

	// `xray api statsquery` emits JSON (`{"stat": [...]}`). Handle both JSON and line-oriented fallback.
	var parsed xrayStatsResponse
	if err := jsonUnmarshalRelaxed(raw, &parsed); err == nil && len(parsed.Stat) > 0 {
		for _, item := range parsed.Stat {
			val := int64(item.Value)
			if val <= 0 {
				continue
			}
			if m := userStatRe.FindStringSubmatch(item.Name); len(m) == 3 {
				c := users[m[1]]
				if m[2] == "uplink" {
					c.Up += val
				} else {
					c.Down += val
				}
				users[m[1]] = c
				continue
			}
			if m := inboundStatRe.FindStringSubmatch(item.Name); len(m) == 3 {
				if m[1] == "mcui-api" {
					continue
				}
				c := inbounds[m[1]]
				if m[2] == "uplink" {
					c.Up += val
				} else {
					c.Down += val
				}
				inbounds[m[1]] = c
			}
		}
	}
	return users, inbounds, nil
}

func pickFreeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
