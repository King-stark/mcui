package tsubasa

import (
	"slices"
	"strconv"
	"testing"
)

func TestAddressPool(t *testing.T) {
	s, err := Parse(nil)
	if err != nil || !s.FEC || !s.Streams || !s.Obfs || !s.HARQ || !s.Gateway {
		t.Fatalf("unexpected defaults %+v, %v", s, err)
	}
	ips := s.ClientIPs()
	if len(ips) != 64 || ips[0] != "10.9.0.2" || ips[63] != "10.9.0.65" || s.ClientCIDR(ips[0]) != "10.9.0.2/24" {
		t.Fatal(ips)
	}
	s, err = Parse([]byte(`{"tunAddr":"172.16.0.6/30","gateway":false,"fec":false}`))
	if err != nil || s.Gateway || s.FEC || !slices.Equal(s.ClientIPs(), []string{"172.16.0.5"}) {
		t.Fatalf("unexpected small subnet %+v, %v", s, err)
	}
}

func TestGenerationSettings(t *testing.T) {
	for _, tc := range []struct {
		raw string
		min int
	}{
		{`{"reorderHold":"30ms"}`, 0},
		{`{"control":false,"reorderDepth":0,"connWindow":"0","clientToClient":false}`, 0},
		{`{"tunAddr6":"fd09::1/64"}`, 300},
		{`{"clientToClient":true}`, 300},
		{`{"connWindow":"256K"}`, 310},
		{`{"reorderDepth":65536}`, 310},
		{`{"control":true}`, 310},
	} {
		s, err := Parse([]byte(tc.raw))
		if err != nil {
			t.Fatal(err)
		}
		for tag, gen := range map[string]int{"": 0, "v1.0.0-rc.3": 0, "v300.04": 300, "v301.01": 301, "v310.29": 310, "v320.100": 320, "v310-dev": 0} {
			if err := s.ValidateVersion(tag); (err == nil) != (gen >= tc.min) {
				t.Errorf("%s on %q: %v", tc.raw, tag, err)
			}
		}
	}
	for _, raw := range []string{`{"reorderHold":"-1s"}`, `{"reorderHold":"40"}`, `{"reorderDepth":65537}`, `{"reorderDepth":-1}`, `{"connWindow":"1.5M"}`, `{"connWindow":"255K"}`, `{"connWindow":"1025G"}`, `{"connWindow":"1G","streams":false}`, `{"control":"unix:/tmp/a"}`, `{"tunAddr6":"::1/64"}`, `{"tunAddr6":"2001:db8::1/64"}`, `{"tunAddr6":"fd09::/64"}`, `{"tunAddr6":"fd09::1/126"}`, `{"tunAddr6":"::ffff:10.0.0.1/120"}`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	s, err := Parse([]byte(`{"tunAddr6":"fd09::2/120"}`))
	if err != nil || s.ClientCIDR("10.9.0.2") != "10.9.0.2/24,fd09::1/120" || s.ClientIPv6("10.9.0.3") != "fd09::3" || s.ClientIPv6("10.9.0.65") != "fd09::41" || s.ClientIPv6("10.9.0.1") != "" {
		t.Fatalf("invalid dual-stack client allocation: %+v %v", s, err)
	}
}

func TestValidateSettings(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{} {}`, `{"password":"x"}`, `{"tunAddr":"10.0.0.1/7"}`, `{"tunAddr":"192.168.0.255/24"}`, `{"tunAddr":"172.20.0.0/24"}`, `{"tunAddr":"::1/64"}`, `{"tunAddr":"10.1.0.1/31"}`, `{"maxRate":"NaNM"}`, `{"maxRate":"12mbps"}`, `{"maxRate":"1G","streams":false}`} {
		if _, err := Parse([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	s, err := Parse([]byte(`{"portEnd":65535,"maxRate":"1.5G"}`))
	if err != nil || s.ValidatePort(65472) != nil || s.ValidatePort(65471) == nil || s.ValidatePort(0) == nil {
		t.Fatalf("port range %+v, %v", s, err)
	}
	pw := `你好#"\test@`
	if got, err := strconv.Unquote(Quote(pw)); err != nil || got != pw || ValidatePassword(pw) != nil || ValidatePassword("x\ny") == nil || ValidatePassword(" ") == nil {
		t.Fatal("password quoting or validation failed")
	}
}
