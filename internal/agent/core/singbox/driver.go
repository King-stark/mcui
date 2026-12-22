package singbox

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
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/pkg/crypto"
	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
)

var versionRE = regexp.MustCompile(`\b([0-9]+\.[0-9]+\.[0-9]+(?:[-+][a-zA-Z0-9.-]+)?)\b`)

type Driver struct {
	mu          sync.Mutex
	baseDir     string
	state       proto.CoreState
	version     string
	hasV2RayAPI bool
	hasClashAPI bool
	errorMsg    string
	progressPct int
	configHash  string
	apiPort     int
	clashSecret string
	cmd         *exec.Cmd
	stopCh      chan struct{}
	done        chan struct{}
	logs        *core.RingLog
	h2cClient   *http.Client
	httpClient  *http.Client
	clash       *clashTrafficTracker
}

func NewDriver(dataDir string) *Driver {
	dir, _ := filepath.Abs(filepath.Join(dataDir, "cores", "sing-box"))
	d := &Driver{
		baseDir:    dir,
		state:      proto.CoreUninstalled,
		logs:       core.NewRingLog(500),
		h2cClient:  newH2CClient(),
		httpClient: netutil.NewSafeHTTPClient(5*time.Minute, netutil.StrictPolicy(), true),
		clash:      newClashTrafficTracker(),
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

func (d *Driver) Type() proto.CoreType { return proto.CoreSingbox }

func (d *Driver) binaryPath() string {
	name := "sing-box"
	if runtime.GOOS == "windows" {
		name = "sing-box.exe"
	}
	return filepath.Join(d.baseDir, name)
}

func (d *Driver) configPath() string    { return filepath.Join(d.baseDir, "config.json") }
func (d *Driver) lkgConfigPath() string { return filepath.Join(d.baseDir, "config.lkg.json") }
func (d *Driver) lkgBlockPath() string  { return filepath.Join(d.baseDir, "config.lkg.blocked") }
func (d *Driver) certDir() string       { return filepath.Join(d.baseDir, "certs") }

func (d *Driver) refreshInstalledVersion() {
	bin := d.binaryPath()
	if st, err := os.Stat(bin); err != nil || st.IsDir() {
		d.state = proto.CoreUninstalled
		d.version = ""
		d.hasV2RayAPI = false
		d.hasClashAPI = false
		return
	}
	ver, hasV2, hasClash := probeVersionAndTags(bin)
	d.version = ver
	d.hasV2RayAPI = hasV2
	d.hasClashAPI = hasClash
	if d.state == proto.CoreUninstalled {
		d.state = proto.CoreStopped
	}
}

func probeVersionAndTags(bin string) (ver string, hasV2RayAPI, hasClashAPI bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "version").CombinedOutput()
	if err != nil {
		return "unknown", false, false
	}
	text := string(out)
	ver = "unknown"
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(strings.ToLower(trimmed), "sing-box version") {
			if m := versionRE.FindStringSubmatch(trimmed); len(m) == 2 {
				ver = "v" + m[1]
			}
		} else if strings.HasPrefix(trimmed, "Tags:") {
			tags := strings.TrimSpace(strings.TrimPrefix(trimmed, "Tags:"))
			for _, tag := range strings.Split(tags, ",") {
				switch strings.TrimSpace(tag) {
				case "with_v2ray_api":
					hasV2RayAPI = true
				case "with_clash_api":
					hasClashAPI = true
				}
			}
		}
	}
	if ver == "unknown" {
		if m := versionRE.FindStringSubmatch(text); len(m) == 2 {
			ver = "v" + m[1]
		}
	}
	return ver, hasV2RayAPI, hasClashAPI
}

func VersionAtLeast(current, minimum string) bool {
	parse := func(value string) ([3]int, bool) {
		var parts [3]int
		value = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(value), "v"), "V")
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
			if err != nil || n < 0 {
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

func (d *Driver) Status() proto.CoreStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	installed := d.state != proto.CoreUninstalled && d.state != proto.CoreInstalling
	return proto.CoreStatus{
		CoreType:    proto.CoreSingbox,
		Installed:   installed,
		Version:     d.version,
		State:       d.state,
		ErrorMsg:    d.errorMsg,
		ProgressPct: d.progressPct,
		ConfigHash:  d.configHash,
		V2RayAPI:    d.hasV2RayAPI,
	}
}

func (d *Driver) RecentLogs(lines int) []string {
	return d.logs.Tail(lines)
}

func (d *Driver) Install(ctx context.Context, req proto.InstallCoreRequest) error {
	expectedSHA256, err := normalizeSHA256(req.SHA256)
	if err != nil {
		return fmt.Errorf("invalid sing-box SHA-256: %w", err)
	}

	d.mu.Lock()
	if d.state == proto.CoreInstalling {
		d.mu.Unlock()
		return errors.New("sing-box installation already in progress")
	}
	wasRunning := d.state == proto.CoreRunning
	prevState := d.state
	oldVersion := d.version
	oldV2 := d.hasV2RayAPI
	oldClash := d.hasClashAPI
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

	if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
		return fail(err)
	}

	tmpArchive, err := os.CreateTemp(d.baseDir, "sing-box-download-*.tar.gz")
	if err != nil {
		return fail(err)
	}
	tmpArchivePath := tmpArchive.Name()
	_ = tmpArchive.Close()
	defer os.Remove(tmpArchivePath)

	if req.ArchivePath != "" {
		if err := copyVerifiedArchive(req.ArchivePath, tmpArchivePath, expectedSHA256); err != nil {
			return fail(err)
		}
	} else if err := d.downloadArchive(ctx, req.ArchiveURL, tmpArchivePath, expectedSHA256); err != nil {
		return fail(err)
	}

	binName := filepath.Base(d.binaryPath())
	stagedFile, err := os.CreateTemp(d.baseDir, "sing-box-stage-*")
	if err != nil {
		return fail(err)
	}
	stagedPath := stagedFile.Name()
	_ = stagedFile.Close()
	defer os.Remove(stagedPath)

	if err := extractBinaryFromTarGz(tmpArchivePath, binName, stagedPath); err != nil {
		return fail(err)
	}
	if err := os.Chmod(stagedPath, 0o755); err != nil {
		return fail(err)
	}

	ver, hasV2, hasClash := probeVersionAndTags(stagedPath)
	if ver == "unknown" {
		return fail(errors.New("downloaded sing-box binary failed smoke test"))
	}
	if !VersionAtLeast(ver, "v1.12.0") {
		return fail(fmt.Errorf("sing-box version %s is below minimum required v1.12.0", ver))
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	backup := filepath.Join(d.baseDir, binName+".previous")
	_ = os.Remove(backup)
	hasBackup := false
	if _, statErr := os.Stat(d.binaryPath()); statErr == nil {
		if linkErr := os.Link(d.binaryPath(), backup); linkErr != nil {
			d.state = prevState
			d.errorMsg = fmt.Sprintf("backup existing sing-box: %v", linkErr)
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

	if err := os.Rename(stagedPath, d.binaryPath()); err != nil {
		if wasRunning {
			_ = d.startLocked()
		}
		d.state = prevState
		d.errorMsg = err.Error()
		d.progressPct = 0
		return fmt.Errorf("install sing-box: %w", err)
	}

	d.version = ver
	d.hasV2RayAPI = hasV2
	d.hasClashAPI = hasClash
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
					d.hasV2RayAPI = oldV2
					d.hasClashAPI = oldClash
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

func copyVerifiedArchive(sourcePath, destPath, expectedSHA256 string) error {
	input, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer output.Close()
	hasher := sha256.New()
	const maxArchiveSize = 256 << 20
	written, err := io.Copy(io.MultiWriter(output, hasher), io.LimitReader(input, maxArchiveSize+1))
	if err != nil {
		return err
	}
	if written > maxArchiveSize {
		return errors.New("sing-box archive too large")
	}
	if hex.EncodeToString(hasher.Sum(nil)) != expectedSHA256 {
		return errors.New("sing-box archive SHA-256 mismatch")
	}
	return output.Sync()
}

func (d *Driver) downloadArchive(ctx context.Context, url, dest, expectedSHA256 string) error {
	expectedSHA256, err := normalizeSHA256(expectedSHA256)
	if err != nil {
		return fmt.Errorf("invalid sing-box SHA-256: %w", err)
	}
	if _, err := netutil.ValidateHTTPURL(url, true); err != nil {
		return fmt.Errorf("invalid sing-box download URL: %w", err)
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
		return errors.New("sing-box archive too large")
	}
	reader := io.LimitReader(resp.Body, maxArchiveSize+1)
	var written int64
	buf := make([]byte, 64*1024)

	for {
		n, rerr := reader.Read(buf)
		if n > 0 {
			if written+int64(n) > maxArchiveSize {
				return errors.New("sing-box archive too large")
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

func extractBinaryFromTarGz(archivePath, binName, destPath string) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	found := false
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if path.Base(hdr.Name) != binName {
			continue
		}
		if found || hdr.Size <= 0 || hdr.Size > 128<<20 {
			return errors.New("invalid sing-box archive entry")
		}
		out, err := os.OpenFile(destPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, io.LimitReader(tr, 128<<20))
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		found = true
	}
	if !found {
		return fmt.Errorf("%s binary missing in archive", binName)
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

func (d *Driver) Uninstall(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.stopLocked()
	if err := os.RemoveAll(d.baseDir); err != nil {
		return err
	}
	d.state = proto.CoreUninstalled
	d.version = ""
	d.hasV2RayAPI = false
	d.hasClashAPI = false
	d.errorMsg = ""
	d.configHash = ""
	d.progressPct = 0
	return nil
}

func (d *Driver) Start(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return errors.New("sing-box is not installed")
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
		return errors.New("sing-box is not installed")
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

func (d *Driver) renderOptsLocked() RenderOptions {
	return RenderOptions{
		APIPort:        d.apiPort,
		UseV2RayAPI:    d.hasV2RayAPI,
		UseClashAPI:    !d.hasV2RayAPI && d.hasClashAPI,
		ClashSecret:    d.clashSecret,
		CertDir:        d.certDir(),
		ManagedCertDir: filepath.Join(filepath.Dir(filepath.Dir(d.baseDir)), "certificates"),
	}
}

func (d *Driver) ApplyState(ctx context.Context, spec proto.DesiredCoreSpec) (proto.ApplyStateResponse, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.state == proto.CoreUninstalled || d.state == proto.CoreInstalling {
		return proto.ApplyStateResponse{}, errors.New("sing-box core is not installed on this node")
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
		if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
			d.errorMsg = fmt.Sprintf("prepare sing-box config revocation marker: %v", err)
			return proto.ApplyStateResponse{}, err
		}
		if err := os.WriteFile(d.lkgBlockPath(), []byte("empty"), 0o600); err != nil {
			d.errorMsg = fmt.Sprintf("block stale sing-box configuration: %v", err)
			return proto.ApplyStateResponse{}, err
		}
		for _, p := range []string{d.configPath(), d.lkgConfigPath()} {
			if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
				d.errorMsg = fmt.Sprintf("remove revoked sing-box configuration: %v", err)
				return proto.ApplyStateResponse{}, err
			}
		}
		d.configHash = "empty"
		d.errorMsg = ""
		return proto.ApplyStateResponse{Applied: true, ConfigHash: "empty"}, nil
	}

	if d.hasV2RayAPI || d.hasClashAPI {
		if d.apiPort == 0 {
			port, err := pickFreeLocalPort()
			if err != nil {
				return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, nil, err)
			}
			d.apiPort = port
		}
		if !d.hasV2RayAPI && d.hasClashAPI && d.clashSecret == "" {
			sec, err := crypto.RandomHex(16)
			if err != nil {
				return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, nil, err)
			}
			d.clashSecret = sec
		}
	}

	rawCfg, hash, err := RenderConfig(spec, d.renderOptsLocked())
	if err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, nil, err)
	}

	if d.state == proto.CoreRunning && d.configHash == hash {
		return proto.ApplyStateResponse{Applied: true, HotApplied: true, ConfigHash: hash}, nil
	}

	if err := os.MkdirAll(d.baseDir, 0o700); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}
	testCfgPath := filepath.Join(d.baseDir, "config.candidate.json")
	if err := os.WriteFile(testCfgPath, rawCfg, 0o600); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}
	defer os.Remove(testCfgPath)

	if err := d.preflightTest(ctx, testCfgPath); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("sing-box config check failed: %w", err))
	}

	previousLKG, lkgErr := os.ReadFile(d.lkgConfigPath())
	if lkgErr != nil && !errors.Is(lkgErr, os.ErrNotExist) {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("read previous sing-box last-known-good config: %w", lkgErr))
	}
	d.stopLocked()
	d.state = proto.CoreStopped
	if err := os.WriteFile(d.lkgBlockPath(), []byte(configDigest(rawCfg)), 0o600); err != nil {
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, fmt.Errorf("block stale sing-box config: %w", err))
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
				d.errorMsg = fmt.Sprintf("%v; remove stale sing-box last-known-good config: %v", err, removeErr)
				return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
			}
		}
		d.errorMsg = err.Error()
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, err)
	}

	if err := os.WriteFile(d.lkgConfigPath(), rawCfg, 0o600); err != nil {
		d.errorMsg = fmt.Sprintf("persist sing-box last-known-good config: %v", err)
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
	}
	if err := os.Remove(d.lkgBlockPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		d.errorMsg = fmt.Sprintf("clear sing-box last-known-good block: %v", err)
		return proto.ApplyStateResponse{}, d.protectCredentialRollback(spec, rawCfg, errors.New(d.errorMsg))
	}
	d.configHash = hash
	d.errorMsg = ""
	return proto.ApplyStateResponse{Applied: true, ConfigHash: hash}, nil
}

func (d *Driver) protectCredentialRollback(spec proto.DesiredCoreSpec, candidate []byte, cause error) error {
	opts := d.renderOptsLocked()
	allowed := func(old []byte) bool {
		if len(candidate) != 0 {
			return safeCredentialRollback(old, candidate)
		}
		return safeCredentialRollbackForSpec(old, spec, opts.CertDir, opts.ManagedCertDir)
	}
	unsafe := false
	foundConfig := false
	for _, p := range []string{d.configPath(), d.lkgConfigPath()} {
		old, err := os.ReadFile(p)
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

func safeCredentialRollbackForSpec(old []byte, spec proto.DesiredCoreSpec, certDirs ...string) bool {
	var certDir, managedCertDir string
	if len(certDirs) > 0 {
		certDir = certDirs[0]
	}
	if len(certDirs) > 1 {
		managedCertDir = certDirs[1]
	}
	candidate := FullConfig{Inbounds: make([]map[string]any, 0, len(spec.Inbounds))}
	for _, ib := range spec.Inbounds {
		if skipInbound(ib) {
			continue
		}
		entries, err := renderInbound(ib, certDir, managedCertDir)
		if err != nil {
			return false
		}
		candidate.Inbounds = append(candidate.Inbounds, entries...)
	}
	raw, err := json.Marshal(candidate)
	if err != nil {
		return false
	}
	return safeCredentialRollback(old, raw)
}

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
		matched := false
		for _, next := range b.Inbounds {
			if !jsonValueEqual(previous["tag"], next["tag"]) ||
				!jsonValueEqual(previous["type"], next["type"]) ||
				!jsonValueEqual(previous["listen"], next["listen"]) ||
				!jsonValueEqual(previous["listen_port"], next["listen_port"]) ||
				!jsonValueEqual(previous["method"], next["method"]) ||
				!jsonValueEqual(previous["detour"], next["detour"]) ||
				!jsonValueEqual(previous["password"], next["password"]) {
				continue
			}
			// Guard against rolling back REALITY keypair or short_id revocations.
			oldTLS, _ := previous["tls"].(map[string]any)
			newTLS, _ := next["tls"].(map[string]any)
			oldReality, _ := oldTLS["reality"].(map[string]any)
			newReality, _ := newTLS["reality"].(map[string]any)
			if oldReality != nil {
				if newReality == nil ||
					!jsonValueEqual(oldReality["private_key"], newReality["private_key"]) ||
					!jsonValueEqual(oldReality["short_id"], newReality["short_id"]) {
					return false
				}
			}
			oldUsers, _ := previous["users"].([]any)
			newUsers, _ := next["users"].([]any)
			for _, u := range oldUsers {
				found := false
				oldJSON, _ := json.Marshal(u)
				for _, cand := range newUsers {
					newJSON, _ := json.Marshal(cand)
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

func (d *Driver) RestoreLKG(_ context.Context) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == proto.CoreUninstalled {
		return nil
	}
	block, err := os.ReadFile(d.lkgBlockPath())
	if err == nil {
		if string(block) == "empty" || string(block) == "revoked" {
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
		return fmt.Errorf("parse sing-box last-known-good config: %w", err)
	}

	// Recover and validate API port if experimental v2ray_api or clash_api is configured.
	if cfg.Experimental != nil {
		updated := false
		if v2, ok := cfg.Experimental["v2ray_api"].(map[string]any); ok {
			if listenAddr, _ := v2["listen"].(string); listenAddr != "" {
				port, err := parseLocalPort(listenAddr)
				if err != nil {
					return err
				}
				freePort, changed, err := ensureFreeOrReallocatePort(port)
				if err != nil {
					return err
				}
				d.apiPort = freePort
				if changed {
					v2["listen"] = fmt.Sprintf("127.0.0.1:%d", freePort)
					updated = true
				}
			}
		} else if clash, ok := cfg.Experimental["clash_api"].(map[string]any); ok {
			if sec, _ := clash["secret"].(string); sec != "" {
				d.clashSecret = sec
			}
			if ctrlAddr, _ := clash["external_controller"].(string); ctrlAddr != "" {
				port, err := parseLocalPort(ctrlAddr)
				if err != nil {
					return err
				}
				freePort, changed, err := ensureFreeOrReallocatePort(port)
				if err != nil {
					return err
				}
				d.apiPort = freePort
				if changed {
					clash["external_controller"] = fmt.Sprintf("127.0.0.1:%d", freePort)
					updated = true
				}
			}
		}
		if updated {
			var err error
			raw, err = json.MarshalIndent(cfg, "", "  ")
			if err != nil {
				return err
			}
			if err := os.WriteFile(d.lkgConfigPath(), raw, 0o600); err != nil {
				return err
			}
			if _, err := os.Stat(d.lkgBlockPath()); err == nil {
				if err := os.WriteFile(d.lkgBlockPath(), []byte(configDigest(raw)), 0o600); err != nil {
					return err
				}
			}
		}
	}

	if err := os.WriteFile(d.configPath(), raw, 0o600); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	d.configHash = hex.EncodeToString(sum[:16])
	return d.startLocked()
}

func parseLocalPort(addr string) (int, error) {
	_, portStr, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return 0, fmt.Errorf("invalid sing-box API address %q: %w", addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid sing-box API port %q", portStr)
	}
	return port, nil
}

func ensureFreeOrReallocatePort(port int) (int, bool, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil {
		_ = ln.Close()
		return port, false, nil
	}
	newPort, err := pickFreeLocalPort()
	if err != nil {
		return 0, false, err
	}
	return newPort, true, nil
}

func (d *Driver) preflightTest(ctx context.Context, cfgPath string) error {
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, d.binaryPath(), "check", "-c", cfgPath)
	cmd.Dir = d.baseDir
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
		return errors.New("no sing-box configuration has been applied yet")
	}
	d.clash.reset()

	cmd := exec.Command(d.binaryPath(), "run", "-c", d.configPath())
	cmd.Dir = d.baseDir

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
					d.errorMsg = "sing-box exited unexpectedly"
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
			return fmt.Errorf("sing-box exited on startup: %w", err)
		}
		return errors.New("sing-box exited immediately")
	case <-time.After(350 * time.Millisecond):
		d.state = proto.CoreRunning
		d.errorMsg = ""
		if !d.hasV2RayAPI && d.hasClashAPI && d.apiPort > 0 {
			go d.clash.runWS(d.apiPort, d.clashSecret, stopCh)
		}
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
		return errors.New("sing-box start blocked until the synchronized configuration is installed")
	}
	if string(block) != configDigest(raw) {
		return errors.New("sing-box start blocked until the synchronized configuration is installed")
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

func (d *Driver) CollectTraffic(ctx context.Context) (map[string]proto.TrafficCounter, map[string]proto.TrafficCounter, error) {
	d.mu.Lock()
	running := d.state == proto.CoreRunning
	apiPort := d.apiPort
	hasV2 := d.hasV2RayAPI
	hasClash := d.hasClashAPI
	clashSecret := d.clashSecret
	d.mu.Unlock()

	if !running || apiPort <= 0 {
		return nil, nil, nil
	}

	if hasV2 {
		qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		return queryV2RayAPIStats(qctx, d.h2cClient, apiPort)
	}
	if hasClash {
		qctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = d.clash.pollOnce(qctx, apiPort, clashSecret)
		cancel()
		users, inbounds := d.clash.drainWithUsers()
		return users, inbounds, nil
	}
	return nil, nil, nil
}

// UsesCertificate reports whether the active sing-box config references certID.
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

func pickFreeLocalPort() (int, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port, nil
}
