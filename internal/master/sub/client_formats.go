package sub

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/proto"
)

// These formats have different quoting rules. Use only their common unquoted
// alphabet for credentials; never escape or rewrite a password or username.
var clientCredential = regexp.MustCompile(`^[A-Za-z0-9._+@-]+$`)
var clientHostLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func clientHost(host string) string {
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		ip := net.ParseIP(host[1 : len(host)-1])
		if ip == nil || !strings.Contains(host, ":") {
			return ""
		}
		return ip.String()
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.String()
	}
	if len(host) > 253 {
		return ""
	}
	for label := range strings.SplitSeq(host, ".") {
		if !clientHostLabel.MatchString(label) {
			return ""
		}
	}
	return host
}

// Remarks may contain section markers, comments or line breaks. Keep ordinary
// names readable and encode other characters distinctly, including '~' itself.
func clientNodeName(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case unicode.IsLetter(r), unicode.IsNumber(r), unicode.Is(unicode.So, r), strings.ContainsRune(" ._-+@()", r):
			b.WriteRune(r)
		default:
			fmt.Fprintf(&b, "~%x~", r)
		}
	}
	return b.String()
}

func clientFieldsOnly(m map[string]any, allowed ...string) bool {
	for key := range m {
		if !slices.Contains(allowed, key) {
			return false
		}
	}
	return true
}

// ClientLines renders node lists, not complete profiles. Accept only ordinary
// TCP configurations; never silently downgrade a wrapped or custom transport.
func ClientLines(ib model.Inbound, cl model.Client, host, name string) map[string]string {
	switch ib.Protocol {
	case proto.ProtocolTrojan, proto.ProtocolShadowsocks, proto.ProtocolSOCKS:
	default:
		return nil
	}
	host, name = clientHost(host), clientNodeName(name)
	if host == "" || name == "" || ib.Port < 1 || ib.Port > 65535 {
		return nil
	}
	var stream, settings map[string]any
	if ib.StreamSettings != "" && (json.Unmarshal([]byte(ib.StreamSettings), &stream) != nil || stream == nil) {
		return nil
	}
	if ib.Settings != "" && (json.Unmarshal([]byte(ib.Settings), &settings) != nil || settings == nil) {
		return nil
	}
	if !clientFieldsOnly(stream, "network", "security", "tlsSettings", "sockopt") {
		return nil
	}
	if network, ok := stream["network"]; ok && network != "tcp" {
		return nil
	}
	if ib.Protocol != proto.ProtocolTrojan {
		if security, ok := stream["security"]; ok && security != "none" {
			return nil
		}
		if stream["tlsSettings"] != nil {
			return nil
		}
	}

	endpoint := net.JoinHostPort(host, strconv.Itoa(ib.Port))
	pwd := cl.Password
	if pwd == "" && ib.Protocol != proto.ProtocolSOCKS {
		pwd = cl.UUID
	}
	switch ib.Protocol {
	case proto.ProtocolTrojan:
		if stream["security"] != "tls" || !clientFieldsOnly(settings, "fallbacks") || !clientCredential.MatchString(pwd) {
			return nil
		}
		tls, ok := stream["tlsSettings"].(map[string]any)
		if !ok && stream["tlsSettings"] != nil {
			return nil
		}
		for key, value := range tls {
			switch key {
			case "serverName", "server_name":
				if s, ok := value.(string); !ok || (s != "" && clientHost(s) == "") {
					return nil
				}
			case "insecure", "selfSigned", "self_signed":
				if _, ok := value.(bool); !ok {
					return nil
				}
			case "certificates", "managedCertificateId": // Server-side only.
			default:
				return nil
			}
		}
		var surgeSNI, loonSNI, qxSNI string
		if sni := tlsSNI(stream); sni != "" {
			surgeSNI, loonSNI, qxSNI = ", sni="+sni, ", tls-name="+sni, ", tls-host="+sni
		}
		insecure := tlsInsecure(stream)
		return map[string]string{
			"surge": fmt.Sprintf("%s = trojan, %s, %d, password=%s%s, skip-cert-verify=%t", name, host, ib.Port, pwd, surgeSNI, insecure),
			"loon":  fmt.Sprintf(`%s = Trojan, %s, %d, "%s"%s, skip-cert-verify=%t`, name, host, ib.Port, pwd, loonSNI, insecure),
			"qx":    fmt.Sprintf("trojan=%s, password=%s, over-tls=true%s, tls-verification=%t, tag=%s", endpoint, pwd, qxSNI, !insecure, name),
		}

	case proto.ProtocolShadowsocks:
		// Exclude plugins, explicit user lists and all SS2022 variants. Without
		// a method, Xray defaults to legacy ChaCha20 but sing-box uses SS2022.
		if ib.ClientCount > 1 || !clientFieldsOnly(settings, "method", "password", "network") {
			return nil
		}
		if n, ok := settings["network"]; ok && n != "tcp" && n != "tcp,udp" && n != "udp,tcp" {
			return nil
		}
		method, present := settings["method"]
		if (!present || method == "") && ib.CoreType != proto.CoreSingbox {
			method = "chacha20-ietf-poly1305"
		}
		switch method {
		case "aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305":
		default:
			return nil
		}
		if serverPwd, ok := settings["password"]; ok && ib.CoreType == proto.CoreSingbox {
			s, valid := serverPwd.(string)
			if !valid {
				return nil
			}
			if s != "" {
				pwd = s
			}
		}
		if !clientCredential.MatchString(pwd) {
			return nil
		}
		return map[string]string{
			"surge": fmt.Sprintf("%s = ss, %s, %d, encrypt-method=%s, password=%s", name, host, ib.Port, method, pwd),
			"loon":  fmt.Sprintf(`%s = Shadowsocks, %s, %d, %s, "%s"`, name, host, ib.Port, method, pwd),
			"qx":    fmt.Sprintf("shadowsocks=%s, method=%s, password=%s, tag=%s", endpoint, method, pwd, name),
		}

	case proto.ProtocolSOCKS:
		if !clientFieldsOnly(settings, "auth", "udp") || !clientCredential.MatchString(cl.Email) || !clientCredential.MatchString(pwd) {
			return nil
		}
		if auth, ok := settings["auth"]; ok && auth != "password" {
			return nil
		}
		return map[string]string{
			"surge": fmt.Sprintf("%s = socks5, %s, %d, %s, %s", name, host, ib.Port, cl.Email, pwd),
			"loon":  fmt.Sprintf(`%s = SOCKS5, %s, %d, %s, "%s"`, name, host, ib.Port, cl.Email, pwd),
			"qx":    fmt.Sprintf("socks5=%s, username=%s, password=%s, tag=%s", endpoint, cl.Email, pwd, name),
		}
	}
	return nil
}

// Count all bindings, not just those of the requesting client. The extra query
// is only needed for node-list output and diagnostics including Shadowsocks.
func (s *Service) setShadowsocksCounts(inbounds []model.Inbound) error {
	var ids []uint
	for _, ib := range inbounds {
		if ib.Protocol == proto.ProtocolShadowsocks {
			ids = append(ids, ib.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var counts []struct {
		InboundID uint
		Bindings  int
	}
	if err := s.db.Model(&model.ClientInbound{}).Where("inbound_id IN ?", ids).
		Select("inbound_id, COUNT(*) AS bindings").Group("inbound_id").Scan(&counts).Error; err != nil {
		return err
	}
	byID := make(map[uint]int, len(counts))
	for _, count := range counts {
		byID[count.InboundID] = count.Bindings
	}
	for i := range inbounds {
		if inbounds[i].Protocol == proto.ProtocolShadowsocks {
			inbounds[i].ClientCount = byID[inbounds[i].ID]
		}
	}
	return nil
}

// BuildClientList keeps bundle order and respects protocol-level exclusions.
// Per-host exclusions have already been applied to each item's ClientLines.
func BuildClientList(bundle *SubscriptionBundle, format string, skip map[string]bool) string {
	if bundle == nil || (format != "surge" && format != "loon" && format != "qx") {
		return ""
	}
	var lines []string
	for _, item := range bundle.LinkItems {
		if skip[strings.ToLower(string(item.Protocol))] {
			continue
		}
		if line := item.ClientLines[format]; line != "" && !strings.ContainsAny(line, "\r\n\u0085\u2028\u2029") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}
