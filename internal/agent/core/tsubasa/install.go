package tsubasa

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/hurried9326/mcui/pkg/netutil"
	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
)

var legacyVersionRE = regexp.MustCompile(`^v\d+\.\d+\.\d+(?:[-+][a-zA-Z0-9.-]+)?$`)

func parseVersionOutput(out string) (string, error) {
	fields := strings.Fields(out)
	if len(fields) >= 2 && fields[0] == "tsubasa-tun" {
		tag := "v" + strings.TrimPrefix(fields[1], "v")
		if tsubasa.IsGenerationTag(tag) || legacyVersionRE.MatchString(tag) {
			return tag, nil
		}
	}
	return "", errors.New("unexpected tsubasa-tun -version output")
}

func probeVersion(ctx context.Context, bin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-version")
	cmd.Env = serverEnv()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("probe tsubasa-tun -version: %w", err)
	}
	return parseVersionOutput(string(out))
}

func (d *Driver) SetHTTPClientForTest(client *http.Client) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.httpClient = client
}

func (d *Driver) openArchive(ctx context.Context, req proto.InstallCoreRequest) (io.ReadCloser, error) {
	if req.ArchivePath != "" {
		return os.Open(req.ArchivePath)
	}
	u, err := netutil.ValidateHTTPURL(req.ArchiveURL, true)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	client := d.httpClient
	d.mu.Unlock()
	resp, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("download Tsubasa: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (d *Driver) stage(ctx context.Context, req proto.InstallCoreRequest, dst *os.File) error {
	sum := strings.TrimSpace(req.SHA256)
	if _, err := hex.DecodeString(sum); err != nil || len(sum) != 2*sha256.Size {
		return errors.New("Tsubasa SHA-256 must be 64 hexadecimal characters")
	}
	src, err := d.openArchive(ctx, req)
	if err != nil {
		return err
	}
	defer src.Close()
	archive, err := os.CreateTemp(d.dir, "download-*.tar.gz")
	if err != nil {
		return err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	h := sha256.New()
	const limit = 256 << 20
	n, err := io.Copy(io.MultiWriter(h, archive), io.LimitReader(src, limit+1))
	if err != nil {
		return err
	}
	if n > limit {
		return errors.New("Tsubasa archive too large")
	}
	if !strings.EqualFold(sum, hex.EncodeToString(h.Sum(nil))) {
		return errors.New("Tsubasa archive SHA-256 mismatch")
	}
	d.mu.Lock()
	d.progress = 80
	d.mu.Unlock()
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := extractBinary(archive, dst); err != nil {
		return fmt.Errorf("extract tsubasa-tun: %w", err)
	}
	return dst.Chmod(0o700)
}

func extractBinary(src io.Reader, dst io.Writer) error {
	gz, err := gzip.NewReader(src)
	if err != nil {
		return err
	}
	defer gz.Close()
	limited := &io.LimitedReader{R: gz, N: 512 << 20}
	tr := tar.NewReader(limited)
	found := false
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		// Official tarballs contain several executables inside a release directory.
		// Never use an archive member name as a filesystem destination.
		name := strings.TrimPrefix(header.Name, "./")
		if path.Base(name) != "tsubasa-tun" {
			continue
		}
		if found || !fs.ValidPath(name) || strings.Contains(name, `\`) || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > 128<<20 {
			return errors.New("invalid or duplicate tsubasa-tun entry")
		}
		if _, err := io.Copy(dst, tr); err != nil {
			return err
		}
		found = true
	}
	// Consume the gzip trailer so a corrupt checksum is not mistaken for EOF.
	if _, err := io.Copy(io.Discard, limited); err != nil {
		return err
	}
	if limited.N == 0 || !found {
		return errors.New("oversized archive or missing tsubasa-tun")
	}
	return nil
}

func (d *Driver) Install(ctx context.Context, req proto.InstallCoreRequest) (retErr error) {
	d.mu.Lock()
	if d.installing {
		d.mu.Unlock()
		return errors.New("Tsubasa installation in progress")
	}
	d.installing, d.progress, d.errorMsg = true, 5, ""
	d.mu.Unlock()
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.installing = false
		if retErr != nil {
			d.progress, d.errorMsg = 0, retErr.Error()
			d.logs.Append(d.errorMsg)
		} else {
			d.progress = 100
		}
	}()
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return err
	}
	staged, err := os.CreateTemp(d.dir, "tsubasa-stage-*")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	if err := errors.Join(d.stage(ctx, req, staged), staged.Close()); err != nil {
		return err
	}
	ver, err := probeVersion(ctx, staged.Name())
	if err != nil {
		return err
	}
	if want := strings.TrimPrefix(strings.TrimSpace(req.Version), "v"); want != "" && "v"+want != ver {
		return fmt.Errorf("tsubasa-tun version mismatch: got %s, expected v%s", ver, want)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.cmd == nil {
		if err := os.Rename(staged.Name(), d.bin()); err != nil {
			return err
		}
		d.state, d.version, d.errorMsg = proto.CoreStopped, ver, ""
		return nil
	}
	// Keep the running binary until download, digest and version checks pass.
	backup := staged.Name() + ".previous"
	if err := os.Link(d.bin(), backup); err != nil {
		return err
	}
	if err := os.Rename(staged.Name(), d.bin()); err != nil {
		_ = os.Remove(backup)
		return err
	}
	previous := d.version
	d.version = ver
	d.stopLocked()
	if err := d.restoreLocked(ctx, false); err != nil {
		if rollback := os.Rename(backup, d.bin()); rollback != nil {
			return errors.Join(err, fmt.Errorf("restore previous tsubasa-tun: %w", rollback))
		}
		d.version = previous
		return errors.Join(err, d.restoreLocked(context.WithoutCancel(ctx), false))
	}
	return os.Remove(backup)
}
