package tsubasa

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/hurried9326/mcui/pkg/proto"
	"github.com/hurried9326/mcui/pkg/tsubasa"
)

// Only the validated inbound is persisted. Never restore arbitrary command lines
// from disk or pass passwords to the process as command-line arguments.
type serverConfig struct {
	inbound  proto.InboundSpec
	settings tsubasa.Settings
	raw      []byte
	hash     string
}

func render(ib proto.InboundSpec) (*serverConfig, error) {
	if ib.Protocol != proto.ProtocolTsubasa {
		return nil, fmt.Errorf("unsupported Tsubasa protocol %q", ib.Protocol)
	}
	ib.Listen = strings.TrimSpace(ib.Listen)
	if ib.Listen != "" && net.ParseIP(ib.Listen) == nil {
		return nil, errors.New("invalid Tsubasa listen IP")
	}
	s, err := tsubasa.Parse(ib.Settings)
	if err != nil {
		return nil, err
	}
	if err := s.ValidatePort(ib.Port); err != nil {
		return nil, err
	}
	pool := s.ClientIPs()
	if len(ib.Users) == 0 || len(ib.Users) > len(pool) {
		return nil, fmt.Errorf("Tsubasa requires 1 to %d peers", len(pool))
	}
	usedIPs, passwords := map[string]bool{}, map[string]bool{}
	users := make([]proto.InboundUserSpec, 0, len(ib.Users))
	for _, user := range ib.Users {
		if err := tsubasa.ValidatePassword(user.Password); err != nil {
			return nil, err
		}
		if passwords[user.Password] {
			return nil, errors.New("Tsubasa peers must have unique passwords")
		}
		if !slices.Contains(pool, user.TunnelIP) || usedIPs[user.TunnelIP] {
			return nil, fmt.Errorf("invalid or duplicate Tsubasa tunnel IP %q", user.TunnelIP)
		}
		usedIPs[user.TunnelIP], passwords[user.Password] = true, true
		users = append(users, proto.InboundUserSpec{Email: user.Email, TunnelIP: user.TunnelIP, Password: user.Password})
	}
	slices.SortFunc(users, func(a, b proto.InboundUserSpec) int { return strings.Compare(a.TunnelIP, b.TunnelIP) })
	ib.Users, ib.Sniffing, ib.StreamSettings = users, nil, nil
	// Persist resolved settings so later changes to defaults cannot widen access.
	ib.Settings, err = json.Marshal(s)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(ib)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &serverConfig{inbound: ib, settings: s, raw: raw, hash: hex.EncodeToString(sum[:16])}, nil
}

func (c *serverConfig) args(peersPath string) []string {
	s := c.settings
	ports := strconv.Itoa(c.inbound.Port)
	if s.PortEnd > c.inbound.Port {
		ports += "-" + strconv.Itoa(s.PortEnd)
	}
	tunAddr := s.TunAddr
	if s.TunAddr6 != "" {
		tunAddr += "," + s.TunAddr6
	}
	args := []string{
		"-mode", "server", "-transport", "udp", "-listen", net.JoinHostPort(c.inbound.Listen, ports),
		"-tun-addr", tunAddr, "-peers", peersPath,
		"-gateway=" + strconv.FormatBool(s.Gateway), "-streams=" + strconv.FormatBool(s.Streams),
		"-fec=" + strconv.FormatBool(s.FEC), "-harq=" + strconv.FormatBool(s.HARQ && s.FEC),
		"-obfs=" + strconv.FormatBool(s.Obfs),
	}
	if s.MaxRate != "" {
		args = append(args, "-max-rate", s.MaxRate)
	}
	if s.ReorderHold != "" {
		args = append(args, "-reorder-hold", s.ReorderHold)
	}
	if s.ClientToClient {
		args = append(args, "-client-to-client=true")
	}
	if s.ReorderDepth != 0 {
		args = append(args, "-reorder-depth", strconv.Itoa(s.ReorderDepth))
	}
	if s.ConnWindow != "" {
		args = append(args, "-conn-window", s.ConnWindow)
	}
	if s.Control {
		// Never allow a supplied path or TCP address for the unauthenticated API.
		args = append(args, "-control", "unix:control.sock")
	}
	return args
}

func (c *serverConfig) peers() []byte {
	var out strings.Builder
	for i, user := range c.inbound.Users {
		// Upstream splits keys on dots, so never use email addresses as TOML section names.
		ips := tsubasa.Quote(user.TunnelIP)
		if ip6 := c.settings.ClientIPv6(user.TunnelIP); ip6 != "" {
			ips += ", " + tsubasa.Quote(ip6)
		}
		fmt.Fprintf(&out, "[peer%d]\npassword = %s\nips = [%s]\n\n", i+1, tsubasa.Quote(user.Password), ips)
	}
	return []byte(out.String())
}

// A failed update can keep the old server only if its listener, access modes
// and every existing password/address binding are still authorized.
func (c *serverConfig) permits(old *serverConfig) bool {
	if old == nil || c.inbound.Tag != old.inbound.Tag || c.inbound.Port != old.inbound.Port || c.inbound.Listen != old.inbound.Listen {
		return false
	}
	a, b := c.settings, old.settings
	if a.TunAddr != b.TunAddr || a.TunAddr6 != b.TunAddr6 || a.PortEnd != b.PortEnd ||
		(!a.Gateway && b.Gateway) || (!a.Streams && b.Streams) ||
		(!a.ClientToClient && b.ClientToClient) || (!a.Control && b.Control) {
		return false
	}
	for _, user := range old.inbound.Users {
		if !slices.Contains(c.inbound.Users, user) {
			return false
		}
	}
	return true
}
