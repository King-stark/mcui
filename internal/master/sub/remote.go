package sub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/hurried9326/mcui/internal/master/model"
	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"
)

const (
	maxRemoteBytes = 2 << 20
	maxRemoteNodes = 2000
)

var (
	ErrRemoteInUse   = errors.New("remote is assigned to a subscription profile; detach it before deleting")
	ErrRemoteChanged = errors.New("remote changed during refresh; reload and try again")
	errRemoteFetch   = errors.New("cannot fetch remote subscription")
	errRemoteData    = errors.New("invalid or unsupported remote subscription")
	errRemoteLimit   = errors.New("remote subscription exceeds size or node limit")
)

func (s *Service) ListRemotes(ctx context.Context) ([]model.SubscriptionRemote, error) {
	var rows []model.SubscriptionRemote
	err := s.db.WithContext(ctx).Select("id", "name", "count", "updated_at").Order("id").Find(&rows).Error
	return rows, err
}

func (s *Service) SaveRemote(ctx context.Context, row *model.SubscriptionRemote) error {
	return s.syncRemote(ctx, row, false, remoteTransport)
}

func (s *Service) RefreshRemote(ctx context.Context, id uint) (model.SubscriptionRemote, error) {
	row := model.SubscriptionRemote{ID: id}
	err := s.syncRemote(ctx, &row, true, remoteTransport)
	return row, err
}

func (s *Service) syncRemote(ctx context.Context, row *model.SubscriptionRemote, refresh bool, transport http.RoundTripper) error {
	db := s.db.WithContext(ctx)
	var old model.SubscriptionRemote
	if row.ID != 0 {
		if err := db.Omit("Entries").First(&old, row.ID).Error; err != nil {
			return err
		}
	}
	if refresh {
		row.Name, row.URL = old.Name, old.URL
	}
	row.Name, row.URL = strings.TrimSpace(row.Name), strings.TrimSpace(row.URL)
	if err := validateCatalogName(row.Name); err != nil {
		return err
	}
	if row.URL == "" {
		row.URL = old.URL
	}
	entries, err := fetchRemote(ctx, transport, row.URL)
	if err != nil {
		return err
	}
	// No transaction across network I/O. Make the millisecond version strictly
	// increasing even for two fast saves, and never upsert a deleted record.
	row.Entries, row.Count = entries, len(entries)
	row.UpdatedAt = max(time.Now().UnixMilli(), old.UpdatedAt+1)
	if row.ID == 0 {
		return db.Create(row).Error
	}
	result := db.Where("updated_at = ?", old.UpdatedAt).Updates(row)
	if result.Error == nil && result.RowsAffected == 0 {
		return ErrRemoteChanged
	}
	return result.Error
}

func (s *Service) DeleteRemote(ctx context.Context, id uint) error {
	return s.catalogWrite(ctx, func(tx *gorm.DB) error {
		var refs int64
		if err := tx.Model(&model.SubscriptionProfile{}).
			Where("EXISTS (SELECT 1 FROM json_each(NULLIF(remote_ids, '')) WHERE value = ?)", id).
			Count(&refs).Error; err != nil {
			return err
		}
		if refs != 0 {
			return ErrRemoteInUse
		}
		return catalogChange(tx.Delete(&model.SubscriptionRemote{}, id))
	})
}

// Exclude non-public special-use ranges that IsGlobalUnicast still accepts.
var remoteBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("3fff::/20"),
}

var remoteIPv6Global = netip.MustParsePrefix("2000::/3")

func remotePublicIP(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !remoteIPv6Global.Contains(ip)) {
		return false
	}
	for _, prefix := range remoteBlocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// No environment proxy. Control checks every actual resolved socket address
// just before connect, including DNS retries and IPv4-mapped IPv6 addresses.
var remoteTransport = &http.Transport{
	DisableKeepAlives:      true,
	TLSHandshakeTimeout:    5 * time.Second,
	MaxResponseHeaderBytes: 64 << 10,
	DialContext: (&net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			dst, err := netip.ParseAddrPort(address)
			if err != nil || !remotePublicIP(dst.Addr()) {
				return errRemoteFetch
			}
			return nil
		},
	}).DialContext,
}

func fetchRemote(ctx context.Context, transport http.RoundTripper, source string) ([]model.RemoteEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil || len(source) > 4096 || req.URL.Scheme != "https" || req.URL.Hostname() == "" || req.URL.User != nil || req.URL.Fragment != "" {
		return nil, errors.New("remote URL must use public HTTPS without userinfo or fragment")
	}
	// One request only (no redirects). Never propagate URL, response or parser errors.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return nil, errRemoteFetch
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errRemoteFetch
	}
	if resp.ContentLength > maxRemoteBytes {
		return nil, errRemoteLimit
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxRemoteBytes+1))
	if err != nil {
		return nil, errRemoteFetch
	}
	return parseRemote(data)
}

func remoteBase64(text string) ([]byte, error) {
	enc := base64.RawStdEncoding
	if strings.ContainsAny(text, "-_") {
		enc = base64.RawURLEncoding
	}
	return enc.DecodeString(strings.TrimRight(text, "="))
}

func parseRemote(data []byte) ([]model.RemoteEntry, error) {
	if len(data) > maxRemoteBytes {
		return nil, errRemoteLimit
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\ufeff"))
	if !strings.Contains(text, ":") {
		decoded, err := remoteBase64(text)
		if err != nil {
			return nil, errRemoteData
		}
		text = strings.TrimSpace(strings.TrimPrefix(string(decoded), "\ufeff"))
	}
	if !utf8.ValidString(text) {
		return nil, errRemoteData
	}
	var entries []model.RemoteEntry
	maybeClash := strings.Contains(text, "proxies")
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if maybeClash && len(entries) == 0 {
			_, value, _ := strings.Cut(line, ":")
			if !strings.HasPrefix(value, "//") {
				return remoteClash([]byte(text))
			}
		}
		if entry, ok := remoteURI(line); ok {
			entries = append(entries, entry)
			if len(entries) > maxRemoteNodes {
				return nil, errRemoteLimit
			}
		}
	}
	if len(entries) == 0 {
		return nil, errRemoteData
	}
	return entries, nil
}

func remoteProtocol(kind string) string {
	switch kind {
	case "ss":
		return "shadowsocks"
	case "socks5":
		return "socks"
	case "hy2":
		return "hysteria2"
	case "vmess", "vless", "trojan", "hysteria", "hysteria2", "tuic", "anytls", "socks", "mieru":
		return kind
	}
	return ""
}

func remoteURI(line string) (model.RemoteEntry, bool) {
	var entry model.RemoteEntry
	kind, body, ok := strings.Cut(line, "://")
	if !ok || len(line) > 16<<10 || strings.IndexFunc(line, profileControl) >= 0 {
		return entry, false
	}
	entry.Protocol = remoteProtocol(kind)
	if entry.Protocol == "" {
		return entry, false
	}
	body, fragment, _ := strings.Cut(body, "#")
	name, err := url.PathUnescape(fragment)
	if err != nil {
		return entry, false
	}
	var host, port string
	if kind == "vmess" {
		raw, err := remoteBase64(body)
		var node struct {
			PS, Add, ID string
			Port        json.Number
		}
		if err != nil || json.Unmarshal(raw, &node) != nil || node.ID == "" {
			return entry, false
		}
		host, port = node.Add, node.Port.String()
		if node.PS != "" {
			name = node.PS
		}
	} else {
		if kind == "ss" && !strings.Contains(body, "@") {
			decoded, err := remoteBase64(body)
			if err != nil {
				return entry, false
			}
			body = string(decoded)
		}
		u, err := url.Parse(kind + "://" + body)
		if err != nil || (u.User.Username() == "" && entry.Protocol != "socks") {
			return entry, false
		}
		host, port = u.Hostname(), u.Port()
	}
	if strings.TrimSpace(name) == "" {
		name = host
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil || p == 0 || strings.TrimSpace(host) == "" || !utf8.ValidString(name) || strings.IndexFunc(name, profileControl) >= 0 {
		return entry, false
	}
	entry.Name, entry.Link = profileText(name, maxProfileNameBytes), line
	return entry, true
}

// Only copy known transport and authentication fields. In particular never
// import providers, rules, plugins, local file paths or dialer configuration.
var remoteClashKeys = map[string][]string{
	"proxy": strings.Fields(`name type server port username password uuid cipher alterId udp tls network flow
		servername sni alpn client-fingerprint fingerprint skip-cert-verify packet-encoding udp-over-tcp
		obfs obfs-password up down ports congestion-controller udp-relay-mode reduce-rtt disable-sni
		ws-opts grpc-opts reality-opts h2-opts`),
	"ws-opts":      {"path", "headers", "max-early-data", "early-data-header-name", "v2ray-http-upgrade"},
	"headers":      {"Host"},
	"grpc-opts":    {"grpc-service-name"},
	"reality-opts": {"public-key", "short-id", "support-x25519mlkem768"},
	"h2-opts":      {"host", "path"},
}

func remoteClashMap(node *yaml.Node, section string) map[string]any {
	out := make(map[string]any)
	for i := 0; i < len(node.Content); i += 2 {
		key, v := node.Content[i].Value, node.Content[i+1]
		if !slices.Contains(remoteClashKeys[section], key) {
			continue
		}
		switch {
		case remoteClashKeys[key] != nil:
			if v.Kind == yaml.MappingNode {
				out[key] = remoteClashMap(v, key)
			}
		case key == "alpn" || key == "host":
			if v.Kind != yaml.SequenceNode || len(v.Content) > 32 {
				continue
			}
			var list []string
			for _, item := range v.Content {
				if item.Kind == yaml.ScalarNode && len(item.Value) <= 255 && strings.IndexFunc(item.Value, profileControl) < 0 {
					list = append(list, item.Value)
				}
			}
			out[key] = list
		case v.Kind == yaml.ScalarNode && v.Tag != "!!null" && len(v.Value) <= 4096 && strings.IndexFunc(v.Value, profileControl) < 0:
			switch key {
			case "port", "alterId", "max-early-data":
				if n, err := strconv.Atoi(v.Value); err == nil {
					out[key] = n
				}
			case "udp", "tls", "skip-cert-verify", "udp-over-tcp", "reduce-rtt", "disable-sni", "v2ray-http-upgrade", "support-x25519mlkem768":
				if b, err := strconv.ParseBool(v.Value); err == nil {
					out[key] = b
				}
			default:
				out[key] = v.Value
			}
		}
	}
	return out
}

func remoteClash(data []byte) ([]model.RemoteEntry, error) {
	// Walk the node tree directly, without expanding aliases or YAML merges.
	var doc yaml.Node
	if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errRemoteData
	}
	root := doc.Content[0].Content
	var entries []model.RemoteEntry
	for i := 0; i < len(root); i += 2 {
		if root[i].Value != "proxies" || root[i+1].Kind != yaml.SequenceNode {
			continue
		}
		if len(root[i+1].Content) > maxRemoteNodes {
			return nil, errRemoteLimit
		}
		for _, node := range root[i+1].Content {
			if node.Kind != yaml.MappingNode {
				continue
			}
			m := remoteClashMap(node, "proxy")
			kind, _ := m["type"].(string)
			protocol := remoteProtocol(kind)
			if kind == "http" { // Only as a Clash proxy, never an arbitrary URI line.
				protocol = kind
			}
			name, _ := m["name"].(string)
			host, _ := m["server"].(string)
			port, _ := m["port"].(int)
			if protocol == "" || strings.TrimSpace(name) == "" || strings.TrimSpace(host) == "" || port < 1 || port > 65535 {
				continue
			}
			entries = append(entries, model.RemoteEntry{Name: name, Protocol: protocol, Clash: m})
		}
		break
	}
	if len(entries) == 0 {
		return nil, errRemoteData
	}
	return entries, nil
}
