package core

import (
	"strings"
	"testing"
)

func TestSOCKSLogRedaction(t *testing.T) {
	log := NewRingLog(2)
	log.Capture(strings.NewReader("inbound/socks[test]: socks5: authentication failed, username=alice, password=a b,c\nnext line\n"))
	lines := log.Tail(2)
	if len(lines) != 2 || lines[0] != "inbound/socks[test]: socks5: authentication failed" || lines[1] != "next line" {
		t.Fatalf("unexpected log: %q", lines)
	}
}
