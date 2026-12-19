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
