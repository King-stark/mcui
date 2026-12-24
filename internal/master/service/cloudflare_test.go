package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hurried9326/mcui/internal/master/model"
)

func TestCloudflareCredentialLifecycle(t *testing.T) {
	db, dir := openTestDB(t)
	s, err := NewACMEService(db, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	first, err := s.SaveCloudflareCredential("", " First ", "example-one")
	if err != nil || first.Name != "First" {
		t.Fatal(first, err)
	}
	if _, err = s.SaveCloudflareCredential("", "first", "duplicate"); err == nil {
		t.Fatal("accepted duplicate name")
	}
	second, err := s.SaveCloudflareCredential("", "Second", "example-two")
	if err != nil {
		t.Fatal(err)
	}
	if stat, err := os.Stat(s.credentialsPath()); err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("unprotected credential file", err)
	}
	s, err = NewACMEService(db, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := newCertificateID()
	row := model.ManagedCertificate{ID: id, CloudflareCredentialID: first.ID, Challenge: "dns-01", Domains: `["node.example.org"]`}
	if err = s.insertCertificate(&row); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteCloudflareCredential(first.ID); err == nil {
		t.Fatal("deleted a referenced credential")
	}
	if err = s.DeleteCloudflareCredential(second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveCloudflareCredential(first.ID, "First", "rotated"); err != nil {
		t.Fatal(err)
	}
	var stored model.ManagedCertificate
	if err = db.First(&stored, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	if token, err := s.certificateToken(&stored); err != nil || token != "rotated" {
		t.Fatal("renewal missed rotation", err)
	}
	legacyID, _ := newCertificateID()
	if err = writeProtectedFile(filepath.Join(s.certDir(legacyID), "cloudflare-token"), []byte("legacy")); err != nil {
		t.Fatal(err)
	}
	if token, err := s.certificateToken(&model.ManagedCertificate{ID: legacyID}); err != nil || token != "legacy" {
		t.Fatal("legacy renewal", err)
	}
	if err = s.Delete(id); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteCloudflareCredential(first.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.insertCertificate(&row); err == nil {
		t.Fatal("accepted missing credential")
	}
}

func TestCloudflareNodeAddresses(t *testing.T) {
	n := model.Node{PublicIPv4: "1.1.1.1", PublicIPv6: "2606:4700:4700::1111"}
	records, err := nodeAddressRecords(n, []string{n.PublicIPv4, n.PublicIPv6})
	if err != nil || !records["A"].Is4() || !records["AAAA"].Is6() {
		t.Fatal(records, err)
	}
	for _, addresses := range [][]string{nil, {"8.8.8.8"}, {n.PublicIPv4, n.PublicIPv4}} {
		if _, err = nodeAddressRecords(n, addresses); err == nil {
			t.Fatal("accepted changed or missing address", addresses)
		}
	}
	for _, ip := range []string{"10.0.0.1", "127.0.0.1", "100.64.1.1", "not-an-ip", "::1", "fe80::1", "fc00::1"} {
		if _, err = nodeAddressRecords(model.Node{PublicIPv4: ip, PublicIPv6: ip}, []string{ip}); err == nil {
			t.Fatal("accepted", ip)
		}
	}
}

type cloudflareTransport func(*http.Request) (*http.Response, error)

func (fn cloudflareTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestCloudflareQuickDNS(t *testing.T) {
	for _, tc := range []struct {
		name, existing, writes string
		conflict               bool
	}{
		{"dual stack", "[]", "A AAAA", false},
		{"retry", `[{"name":"node.example.org","type":"A","content":"1.1.1.1"}]`, "AAAA", false},
		{"match", `[{"name":"node.example.org","type":"A","content":"1.1.1.1"},{"name":"node.example.org","type":"AAAA","content":"2606:4700:4700::1111"}]`, "", false},
		{"conflict before A", `[{"name":"node.example.org","type":"AAAA","content":"2606:4700:4700::2222"}]`, "", true},
		{"proxied", `[{"name":"node.example.org","type":"A","content":"1.1.1.1","proxied":true}]`, "", true},
		{"alias", `[{"name":"node.example.org","type":"CNAME"}]`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dns := newCloudflareDNS("test-token")
			want := map[string]netip.Addr{"A": netip.MustParseAddr("1.1.1.1"), "AAAA": netip.MustParseAddr("2606:4700:4700::1111")}
			var writes []string
			dns.client.Transport = cloudflareTransport(func(r *http.Request) (*http.Response, error) {
				if r.Header.Get("Authorization") != "Bearer test-token" {
					t.Fatal("missing authorization")
				}
				body := `{"success":true}`
				switch {
				case strings.HasSuffix(r.URL.Path, "/zones"):
					body = `{"success":true,"result":[{"id":"zone1"}]}`
				case r.Method == "GET" && r.URL.Query().Get("name") == "node.example.org":
					body = `{"success":true,"result":` + tc.existing + `}`
				case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/zones/zone1/dns_records"):
					var rec struct {
						Type, Name, Content string
						Proxied             *bool
					}
					if json.NewDecoder(r.Body).Decode(&rec) != nil || rec.Name != "node.example.org" || rec.Proxied == nil || *rec.Proxied || rec.Content != want[rec.Type].String() {
						t.Fatal("bad DNS payload", rec)
					}
					writes = append(writes, rec.Type)
				default:
					t.Fatal(r.Method, r.URL)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			err := dns.ensureAddresses(context.Background(), "node.example.org", want)
			if (err != nil) != tc.conflict || strings.Join(writes, " ") != tc.writes {
				t.Fatal(err, writes)
			}
		})
	}
}
