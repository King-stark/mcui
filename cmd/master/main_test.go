package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestShutdownDrainsBothListeners(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered := make(chan struct{}, 2)
	hold, release := context.WithCancel(t.Context())
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entered <- struct{}{}
		<-hold.Done()
		w.WriteHeader(http.StatusNoContent)
	})
	sub := httptest.NewServer(handler)
	defer sub.Close()
	defer release()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	panel := &http.Server{Handler: handler}
	closing := make(chan struct{}, 2)
	for _, srv := range []*http.Server{panel, sub.Config} {
		srv.RegisterOnShutdown(func() { closing <- struct{}{} })
	}
	done := make(chan error, 1)
	go func() {
		done <- serveUntilShutdown(ctx, func() error { return panel.Serve(ln) }, panel, sub.Config)
	}()
	responses := make(chan int, 2)
	for _, url := range []string{"http://" + ln.Addr().String(), sub.URL} {
		go func() {
			resp, err := http.Get(url)
			if err != nil {
				responses <- 0
				return
			}
			resp.Body.Close()
			responses <- resp.StatusCode
		}()
	}
	waitBoth := func(ch <-chan struct{}) {
		t.Helper()
		for range 2 {
			select {
			case <-ch:
			case <-time.After(3 * time.Second):
				t.Fatal("both listeners did not reach expected state")
			}
		}
	}
	waitBoth(entered)
	cancel()
	waitBoth(closing)
	select {
	case <-done:
		t.Fatal("shutdown returned before in-flight requests completed")
	default:
	}
	release()
	if err := <-done; !errors.Is(err, http.ErrServerClosed) {
		t.Fatalf("serve returned %v", err)
	}
	for range 2 {
		if status := <-responses; status != http.StatusNoContent {
			t.Fatalf("unexpected response: %d", status)
		}
	}
}

func TestValidateTLSOptionsRequiresCertificateAndKeyTogether(t *testing.T) {
	tests := []struct {
		name    string
		cert    string
		key     string
		wantTLS bool
		wantErr bool
	}{
		{name: "HTTP", wantTLS: false},
		{name: "TLS", cert: "cert.pem", key: "key.pem", wantTLS: true},
		{name: "missing key", cert: "cert.pem", wantErr: true},
		{name: "missing certificate", key: "key.pem", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotTLS, err := validateTLSOptions(test.cert, test.key)
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, test.wantErr)
			}
			if err == nil && gotTLS != test.wantTLS {
				t.Fatalf("TLS enabled = %v, want %v", gotTLS, test.wantTLS)
			}
		})
	}
}
