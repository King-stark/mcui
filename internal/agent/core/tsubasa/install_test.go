package tsubasa

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hurried9326/mcui/pkg/proto"
)

const releaseBin = "tsubasa-1.0.0-rc.3-linux-amd64/tsubasa-tun"

func testArchive(t *testing.T, binary string, names ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range names {
		h := tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(binary))}
		if name == "link" {
			h = tar.Header{Name: releaseBin, Typeflag: tar.TypeSymlink, Linkname: "tsubasa-server"}
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			if _, err := tw.Write([]byte(binary)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func localInstall(t *testing.T, binary string) proto.InstallCoreRequest {
	t.Helper()
	data := testArchive(t, binary, "tsubasa-server", releaseBin, "README.md")
	p := filepath.Join(t.TempDir(), "release.tar.gz")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return proto.InstallCoreRequest{ArchivePath: p, SHA256: fmt.Sprintf("%X", sha256.Sum256(data)), Version: "v1.0.0-rc.3"}
}

func TestParseVersionOutput(t *testing.T) {
	for output, want := range map[string]string{
		"tsubasa-tun 310.29 (wire protocol 2; go1.27.3 linux/amd64; fec avx2)\n": "v310.29",
		"tsubasa-tun 300.04 (wire protocol 1; go1.27.3 linux/arm64; fec table)":  "v300.04",
		"tsubasa-tun v301.01":                      "v301.01",
		"tsubasa-tun 1.0.0-rc.3 (wire protocol 1)": "v1.0.0-rc.3",
		"tsubasa-tun 310-dev":                      "",
		"tsubasa-tun 310.29bad":                    "",
		"tsubasa-server 310.29":                    "",
		"":                                         "",
	} {
		got, err := parseVersionOutput(output)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("parseVersionOutput(%q) = %q, %v; want %q", output, got, err, want)
		}
	}
}

func TestExtractOnlyTun(t *testing.T) {
	data := testArchive(t, "tun", "README", "tsubasa-server", releaseBin)
	var dst bytes.Buffer
	if err := extractBinary(bytes.NewReader(data), &dst); err != nil || dst.String() != "tun" {
		t.Fatalf("extract: %v, got %q", err, dst.String())
	}
	for _, names := range [][]string{{"tsubasa-server"}, {"link"}, {"../tsubasa-tun"}, {"/tsubasa-tun"}, {releaseBin, "./tsubasa-tun"}} {
		if err := extractBinary(bytes.NewReader(testArchive(t, "tun", names...)), &dst); err == nil {
			t.Errorf("accepted %v", names)
		}
	}
	if err := extractBinary(bytes.NewReader(data[:len(data)-1]), &dst); err == nil {
		t.Fatal("accepted truncated gzip trailer")
	}
}

func TestInstallChecksSHA256(t *testing.T) {
	d := NewDriver(t.TempDir())
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("not a release"))
	}))
	defer srv.Close()
	d.SetHTTPClientForTest(srv.Client())
	for _, digest := range []string{"", "bad", strings.Repeat("z", 64)} {
		if err := d.Install(t.Context(), proto.InstallCoreRequest{SHA256: digest, ArchiveURL: srv.URL}); err == nil || requests.Load() != 0 {
			t.Fatalf("invalid SHA accepted: %q, requests=%d", digest, requests.Load())
		}
	}
	err := d.Install(t.Context(), proto.InstallCoreRequest{SHA256: strings.Repeat("0", 64), ArchiveURL: srv.URL})
	if err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") || requests.Load() != 1 {
		t.Fatalf("checksum verification: %v", err)
	}
	if st := d.Status(); st.Installed || st.ErrorMsg == "" || st.State != proto.CoreUninstalled {
		t.Fatalf("failed installation status: %+v", st)
	}
}
