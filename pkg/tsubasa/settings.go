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
	"unicode"
	"unicode/utf8"
)

const MaxClients = 64

type Settings struct {
	TunAddr string `json:"tunAddr"`
	PortEnd int    `json:"portEnd"`
	Gateway bool   `json:"gateway"`
	Streams bool   `json:"streams"`
	FEC     bool   `json:"fec"`
	HARQ    bool   `json:"harq"`
	Obfs    bool   `json:"obfs"`
	MaxRate string `json:"maxRate"`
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

func (s Settings) ClientCIDR(ip string) string {
	_, mask, _ := strings.Cut(s.TunAddr, "/")
	return ip + "/" + mask
}

func ValidatePassword(pw string) error {
	if strings.TrimSpace(pw) == "" || !utf8.ValidString(pw) || strings.IndexFunc(pw, unicode.IsControl) != -1 {
		return errors.New("tsubasa requires a nonempty password without control characters")
	}
	return nil
}

// Quote matches the Go-style string escapes accepted by both upstream config parsers.
func Quote(s string) string { return strconv.Quote(s) }
