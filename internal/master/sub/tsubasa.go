package sub

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/internal/master/model"
	"github.com/hurried9326/mcui/pkg/tsubasa"
)

// Yamabiko imports only a single host:port, not a port range. Use the first
// listening port or the public port substituted by the host rule.
func buildTsubasaShare(ib model.Inbound, password, tunnelIP, host, remark string) (string, string) {
	settings, err := tsubasa.Parse([]byte(ib.Settings))
	if err != nil || tsubasa.ValidatePassword(password) != nil || !slices.Contains(settings.ClientIPs(), tunnelIP) {
		return "", ""
	}
	if host == "" || ib.Port < 1 || ib.Port > 65535 {
		return "", ""
	}
	server := net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(ib.Port))
	prefix := "none"
	if settings.Obfs {
		prefix = "tls"
	}
	link := url.URL{
		Scheme:   "tsubasa",
		User:     url.User(password),
		Host:     server,
		RawQuery: url.Values{"transport": {"udp"}, "obfs": {prefix}}.Encode(),
		Fragment: remark,
	}

	// The URI has no fields for the assigned tunnel address or FEC. Keep
	// these in a standalone profile for this binding, not global defaults.
	config := fmt.Sprintf(`password = %s
exits = [%s]
active = "main"
transport = "udp"
tun-addr = %s

[fec]
enabled = %t
harq = %t

[obfs]
enabled = %t
prefix = %s

[streams]
tcp = %t
udp = false
`, tsubasa.Quote(password), tsubasa.Quote("main="+server), tsubasa.Quote(settings.ClientCIDR(tunnelIP)),
		settings.FEC, settings.FEC && settings.HARQ, settings.Obfs, tsubasa.Quote(prefix), settings.Streams)
	if settings.TunAddr6 != "" {
		config += "\n[route]\nipv6 = \"tunnel\"\n"
	}
	return link.String(), config
}
