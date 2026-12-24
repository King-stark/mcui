package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/hurried9326/mcui/internal/master/model"
)

func newCloudflareDNS(token string) *cloudflareDNS {
	return &cloudflareDNS{token: token, client: &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Require an explicit snapshot of the addresses the administrator saw. A new
// heartbeat must not silently change the destination between selection and POST.
func nodeAddressRecords(node model.Node, addresses []string) (map[string]netip.Addr, error) {
	if len(addresses) < 1 || len(addresses) > 2 {
		return nil, errors.New("select one or both node public IPs")
	}
	records := make(map[string]netip.Addr)
	for _, value := range addresses {
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.Zone() != "" || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() || netip.MustParsePrefix("100.64.0.0/10").Contains(ip) || netip.MustParsePrefix("0.0.0.0/8").Contains(ip) {
			return nil, errors.New("DNS requires a public node address")
		}
		kind, reported := "AAAA", node.PublicIPv6
		if ip.Is4() {
			kind, reported = "A", node.PublicIPv4
		}
		if value != reported || records[kind].IsValid() {
			return nil, errors.New("node address missing or changed; refresh nodes and select again")
		}
		records[kind] = ip
	}
	return records, nil
}

func (s *ACMEService) publishNodeDNS(ctx context.Context, domains []string, req CreateManagedCertificateRequest) error {
	if len(domains) != 1 || strings.HasPrefix(domains[0], "*.") || req.DNSNodeID == 0 {
		return errors.New("quick DNS requires one non-wildcard domain and a node")
	}
	s.dnsMu.Lock()
	defer s.dnsMu.Unlock()
	var node model.Node
	if err := s.db.First(&node, req.DNSNodeID).Error; err != nil || !node.Enabled {
		return errors.New("DNS node missing or disabled")
	}
	records, err := nodeAddressRecords(node, req.DNSAddresses)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(req.CloudflareToken)
	if req.CloudflareCredentialID != "" {
		token, err = s.credentialToken(req.CloudflareCredentialID)
		if err != nil {
			return err
		}
	}
	return newCloudflareDNS(token).ensureAddresses(ctx, domains[0], records)
}

// Check every requested family before writing. Never change or remove an
// existing DNS record. Repeating a partially completed request is safe.
func (d *cloudflareDNS) ensureAddresses(ctx context.Context, domain string, want map[string]netip.Addr) error {
	zone, err := d.findZone(ctx, domain)
	if err != nil {
		return err
	}
	endpoint := "zones/" + url.PathEscape(zone) + "/dns_records"
	var list struct {
		Success bool `json:"success"`
		Result  []struct {
			Type    string `json:"type"`
			Name    string `json:"name"`
			Content string `json:"content"`
			Proxied bool   `json:"proxied"`
		} `json:"result"`
		Info struct {
			Pages int `json:"total_pages"`
		} `json:"result_info"`
	}
	if err := d.request(ctx, http.MethodGet, endpoint+"?name="+url.QueryEscape(domain)+"&per_page=100", nil, &list); err != nil {
		return err
	}
	if !list.Success || list.Result == nil || list.Info.Pages > 1 {
		return errors.New("could not verify all Cloudflare DNS records")
	}
	present := map[string]bool{}
	for _, row := range list.Result {
		if !strings.EqualFold(row.Name, domain) {
			return errors.New("unexpected Cloudflare DNS result")
		}
		if row.Type == "CNAME" || row.Proxied {
			return fmt.Errorf("%s already has a CNAME or proxied record", domain)
		}
		if target, ok := want[row.Type]; ok {
			ip, err := netip.ParseAddr(row.Content)
			if err != nil || ip != target {
				return fmt.Errorf("conflicting %s record for %s; review it in Cloudflare", row.Type, domain)
			}
			present[row.Type] = true
		}
	}
	for _, kind := range []string{"A", "AAAA"} {
		ip, ok := want[kind]
		if !ok || present[kind] {
			continue
		}
		body, _ := json.Marshal(map[string]any{"type": kind, "name": domain, "content": ip.String(), "ttl": 120, "proxied": false})
		var result struct {
			Success bool `json:"success"`
		}
		err := d.request(ctx, http.MethodPost, endpoint, body, &result)
		if err != nil || !result.Success {
			return fmt.Errorf("could not confirm %s for %s; check Cloudflare for partial changes before retrying", kind, domain)
		}
	}
	return nil
}
