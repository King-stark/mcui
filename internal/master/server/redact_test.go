package server

import (
	"strings"
	"testing"
)

func TestSOCKSOutboundRedaction(t *testing.T) {
	raw := `{"protocol":"socks","settings":{"servers":[{"users":[{"user":"alice","pass":"secret"}]}]}}`
	got := redactJSONSecrets(raw)
	if strings.Contains(got, "secret") || !strings.Contains(got, redactedPlaceholder) || !strings.Contains(got, "alice") {
		t.Fatal("SOCKS outbound password was not redacted correctly")
	}
}
