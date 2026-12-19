package server

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestYamabikoSubscriptionFormat(t *testing.T) {
	for query, want := range map[string]string{"": "base64", "?format=raw": "raw", "?format=info": "info"} {
		r := httptest.NewRequest(http.MethodGet, "/sub/example"+query, nil)
		r.Header.Set("User-Agent", "Yamabiko")
		r.Header.Set("Accept", "application/json")
		if got := subscriptionFormat(r); got != want {
			t.Errorf("Yamabiko %q: got %q, want %q", query, got, want)
		}
	}
}

func TestOpenAPITsubasaCoreType(t *testing.T) {
	schemas := buildOpenAPISpec()["components"].(map[string]any)["schemas"].(map[string]any)
	props := schemas["InboundInput"].(map[string]any)["properties"].(map[string]any)
	cores := props["coreType"].(map[string]any)["enum"].([]string)
	if !slices.Contains(cores, "tsubasa") {
		t.Fatalf("missing tsubasa in InboundInput.coreType: %v", cores)
	}
}
