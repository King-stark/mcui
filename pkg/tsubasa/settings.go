// Package tsubasa defines the settings shared by the panel, subscription renderer and Agent.
package tsubasa

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxClients = 64

type Settings struct {
	TunAddr        string `json:"tunAddr"`
	PortEnd        int    `json:"portEnd"`
	Gateway        bool   `json:"gateway"`
	Streams        bool   `json:"streams"`
	FEC            bool   `json:"fec"`
	HARQ           bool   `json:"harq"`
	Obfs           bool   `json:"obfs"`
	MaxRate        string `json:"maxRate"`
	ReorderHold    string `json:"reorderHold,omitempty"`
	TunAddr6       string `json:"tunAddr6,omitempty"`
	ClientToClient bool   `json:"clientToClient,omitempty"`
	ReorderDepth   int    `json:"reorderDepth,omitempty"`
	ConnWindow     string `json:"connWindow,omitempty"`
	Control        bool   `json:"control,omitempty"`
}

func Parse(raw []byte) (Settings, error) {
	s := Settings{TunAddr: "10.9.0.1/24", Gateway: true, Streams: true, FEC: true, HARQ: true, Obfs: true}
	if raw = bytes.TrimSpace(raw); len(raw) != 0 {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&s); err != nil {
			return Settings{}, fmt.Errorf("tsubasa settings: %w", err)
		}
		if raw[0] != '{' || dec.Decode(new(any)) != io.EOF {
			return Settings{}, errors.New("tsubasa settings must be a JSON object")
		}
	}
	p, err := netip.ParsePrefix(s.TunAddr)
	if err != nil || !p.Addr().Is4() || !p.Masked().Addr().IsPrivate() || p.Bits() > 30 {
		return Settings{}, errors.New("tsubasa tunAddr must be a private IPv4 host with a CIDR prefix, e.g. 10.9.0.1/24")
	}
	// A private first address alone does not rule out a prefix spanning public networks.
	last := broadcast(p)
	if !last.IsPrivate() || p.Addr() == p.Masked().Addr() || p.Addr() == last {
		return Settings{}, errors.New("tsubasa tunAddr must be a usable host in a private subnet")
	}
	if s.PortEnd < 0 || s.PortEnd > 65535 {
		return Settings{}, errors.New("tsubasa portEnd must be 0..65535")
	}
	s.TunAddr6 = strings.TrimSpace(s.TunAddr6)
	if s.TunAddr6 != "" {
		p6, err := netip.ParsePrefix(s.TunAddr6)
		if err != nil || !p6.Addr().Is6() || p6.Addr().Is4In6() || !p6.Addr().IsPrivate() || p6.Bits() < 64 || p6.Bits() > 120 || p6.Addr() == p6.Masked().Addr() {
			return Settings{}, errors.New("Tsubasa tunAddr6 must be a unique-local IPv6 host with a /64 to /120 prefix, e.g. fd09::1/64")
		}
	}
	s.ReorderHold = strings.TrimSpace(s.ReorderHold)
	if s.ReorderHold != "" {
		hold, err := time.ParseDuration(s.ReorderHold)
		if err != nil || hold < 0 {
			return Settings{}, errors.New("Tsubasa reorderHold must be a non-negative duration, e.g. 40ms")
		}
		if hold == 0 {
			s.ReorderHold = ""
		}
	}
	if s.ReorderDepth < 0 || s.ReorderDepth > 65536 {
		return Settings{}, errors.New("Tsubasa reorderDepth must be 0..65536")
	}
	s.ConnWindow = strings.TrimSpace(s.ConnWindow)
	if s.ConnWindow == "0" {
		s.ConnWindow = ""
	}
	if s.ConnWindow != "" {
		if !s.Streams {
			return Settings{}, errors.New("Tsubasa connWindow requires streams")
		}
		n := len(s.ConnWindow) - 1
		scale := map[byte]uint64{'K': 1 << 10, 'k': 1 << 10, 'M': 1 << 20, 'm': 1 << 20, 'G': 1 << 30, 'g': 1 << 30}[s.ConnWindow[n]]
		value, err := strconv.ParseUint(s.ConnWindow[:n], 10, 64)
		if err != nil || scale == 0 || value > (1<<40)/scale || value*scale < 256<<10 {
			return Settings{}, errors.New("Tsubasa connWindow must be a whole number with K, M or G, from 256K to 1024G")
		}
	}
	s.MaxRate = strings.TrimSpace(s.MaxRate)
	switch s.MaxRate {
	case "", "none", "0":
		s.MaxRate = ""
	default:
		if !s.Streams {
			return Settings{}, errors.New("tsubasa maxRate requires streams")
		}
		n := len(s.MaxRate) - 1
		mult := map[string]float64{"k": 1e3, "m": 1e6, "g": 1e9}[strings.ToLower(s.MaxRate[n:])]
		value, err := strconv.ParseFloat(s.MaxRate[:n], 64)
		if bits := value * mult; err != nil || math.IsNaN(bits) || bits < 1 || bits > math.MaxInt64/2 {
			return Settings{}, errors.New("tsubasa maxRate must be a positive rate such as 100M or 1.5G")
		}
	}
	return s, nil
}

// ValidateVersion uses the installed binary, never the desired or latest release.
// Unknown versions can use only the legacy settings.
func (s Settings) ValidateVersion(tag string) error {
	generation := Generation(tag)
	if generation < 300 && (s.TunAddr6 != "" || s.ClientToClient) {
		return fmt.Errorf("Tsubasa tunAddr6 and clientToClient require generation 300 or later (target %q)", tag)
	}
	if generation < 310 && (s.ReorderDepth != 0 || s.ConnWindow != "" || s.Control) {
		return fmt.Errorf("Tsubasa reorderDepth, connWindow and control require generation 310 or later (target %q)", tag)
	}
	return nil
}

func (s Settings) ValidatePort(port int) error {
	if port < 1 || port > 65535 || s.PortEnd > 65535 || (s.PortEnd != 0 && (s.PortEnd < port || s.PortEnd-port >= 64)) {
		return errors.New("tsubasa requires 1 to 64 consecutive UDP ports within 1..65535")
	}
	return nil
}

func broadcast(p netip.Prefix) netip.Addr {
	b := p.Masked().Addr().As4()
	for i := p.Bits(); i < 32; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	return netip.AddrFrom4(b)
}

// ClientIPs excludes network, broadcast and gateway even if the gateway is not .1.
func (s Settings) ClientIPs() []string {
	p := netip.MustParsePrefix(s.TunAddr)
	last := broadcast(p)
	var ips []string
	for ip := p.Masked().Addr().Next(); ip != last && len(ips) < MaxClients; ip = ip.Next() {
		if ip != p.Addr() {
			ips = append(ips, ip.String())
		}
	}
	return ips
}

// ClientIPv6 pairs the two address pools by lease position, not by the order
// of active users. Disabling another peer cannot change this address.
func (s Settings) ClientIPv6(ip string) string {
	if s.TunAddr6 == "" {
		return ""
	}
	p := netip.MustParsePrefix(s.TunAddr6)
	addr := p.Masked().Addr()
	for _, v4 := range s.ClientIPs() {
		addr = addr.Next()
		if addr == p.Addr() {
			addr = addr.Next()
		}
		if v4 == ip {
			return addr.String()
		}
	}
	return ""
}

func (s Settings) ClientCIDR(ip string) string {
	_, mask, _ := strings.Cut(s.TunAddr, "/")
	cidr := ip + "/" + mask
	if v6 := s.ClientIPv6(ip); v6 != "" {
		_, mask6, _ := strings.Cut(s.TunAddr6, "/")
		cidr += "," + v6 + "/" + mask6
	}
	return cidr
}

func ValidatePassword(pw string) error {
	if strings.TrimSpace(pw) == "" || !utf8.ValidString(pw) || strings.IndexFunc(pw, unicode.IsControl) != -1 {
		return errors.New("tsubasa requires a nonempty password without control characters")
	}
	return nil
}

// Quote matches the Go-style string escapes accepted by both upstream config parsers.
func Quote(s string) string { return strconv.Quote(s) }
