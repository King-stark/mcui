package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/hurried9326/mcui/internal/master/db"
	"github.com/hurried9326/mcui/internal/master/hub"
	"github.com/hurried9326/mcui/internal/master/server"
	"github.com/hurried9326/mcui/internal/master/service"
	"github.com/hurried9326/mcui/internal/master/tunnel"
)

var MasterVersion = "dev"

func main() {
	defaultTrustedProxies := "127.0.0.1/32,::1/128"
	if v, ok := os.LookupEnv("MCUI_TRUSTED_PROXIES"); ok {
		defaultTrustedProxies = v
	}
	defaultBasePath := os.Getenv("MCUI_BASE_PATH")
	defaultSubPath := os.Getenv("MCUI_SUB_PATH")
	defaultSubAddr := os.Getenv("MCUI_SUB_ADDR")
	var (
		dbPath         = flag.String("db", "./data/mcui.db", "Path to SQLite database")
		addr           = flag.String("addr", "127.0.0.1:2053", "HTTP(S) listen address")
		binDir         = flag.String("bin-dir", "./bin", "Directory holding prebuilt mcui-agent binaries")
		basePath       = flag.String("base-path", defaultBasePath, "Optional custom panel URL base path (e.g. /panel-secret)")
		subPath        = flag.String("sub-path", defaultSubPath, "Optional custom subscription URL subpath (default /sub)")
		tlsCert        = flag.String("tls-cert", "", "Optional TLS certificate PEM path")
		tlsKey         = flag.String("tls-key", "", "Optional TLS private key PEM path")
		subAddr        = flag.String("sub-addr", defaultSubAddr, "Optional standalone subscription HTTP(S) listen address (e.g. :2096)")
		subTLSCert     = flag.String("sub-tls-cert", "", "Optional TLS certificate PEM path for standalone subscription listener")
		subTLSKey      = flag.String("sub-tls-key", "", "Optional TLS private key PEM path for standalone subscription listener")
		trustedProxies = flag.String("trusted-proxies", defaultTrustedProxies, "Comma-separated trusted reverse proxy IPs or CIDRs for X-Forwarded-For / X-Real-IP / X-Forwarded-Proto")
		resetTOTPUser  = flag.String("reset-totp-user", "", "Emergency CLI recovery: disable 2FA and revoke active sessions for the given username, then exit")
		version        = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()
	if *version {
		fmt.Println(MasterVersion)
		return
	}
	if *resetTOTPUser != "" {
		gdb, err := db.Open(*dbPath)
		if err != nil {
			slog.Error("failed to open database", "err", err)
			os.Exit(1)
		}
		if err := service.EmergencyResetTOTP(gdb, *resetTOTPUser); err != nil {
			slog.Error("failed to reset TOTP", "username", *resetTOTPUser, "err", err)
			os.Exit(1)
		}
		fmt.Printf("2FA disabled and sessions revoked for user %q\n", *resetTOTPUser)
		return
	}
	tlsEnabled, err := validateTLSOptions(*tlsCert, *tlsKey)
	if err != nil {
		slog.Error("invalid TLS options", "err", err)
		os.Exit(2)
	}
	subTLSEnabled, err := validateTLSOptions(*subTLSCert, *subTLSKey)
	if err != nil {
		slog.Error("invalid subscription TLS options", "err", err)
		os.Exit(2)
	}

	gdb, err := db.Open(*dbPath)
	if err != nil {
		slog.Error("failed to open database", "err", err)
		os.Exit(1)
	}

	tunnels := tunnel.NewManager()
	wsHub := hub.New()
	srv, err := server.New(gdb, tunnels, wsHub, server.Config{
		BinDir:         *binDir,
		DataDir:        filepath.Dir(*dbPath),
		BasePath:       *basePath,
		SubPath:        *subPath,
		TrustedProxies: []string{*trustedProxies},
		DockerNetwork:  server.DockerNetworkFromEnv(),
	})
	if err != nil {
		slog.Error("failed to initialize master server", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv.StartBackgroundLoop(ctx)

	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	var subSrv *http.Server
	if *subAddr != "" {
		subSrv = &http.Server{
			Addr:              *subAddr,
			Handler:           srv.SubscriptionHandler(),
			ReadHeaderTimeout: 10 * time.Second,
		}
		go func() {
			slog.Info("mcui-master subscription listener started", "addr", *subAddr, "tls", subTLSEnabled)
			var serr error
			if subTLSEnabled {
				serr = subSrv.ListenAndServeTLS(*subTLSCert, *subTLSKey)
			} else {
				serr = subSrv.ListenAndServe()
			}
			if serr != nil && serr != http.ErrServerClosed {
				slog.Error("subscription listener exited with error", "err", serr)
			}
		}()
	}

	slog.Info("mcui-master listening", "addr", *addr, "tls", tlsEnabled, "version", MasterVersion)
	err = serveUntilShutdown(ctx, func() error {
		if tlsEnabled {
			return httpSrv.ListenAndServeTLS(*tlsCert, *tlsKey)
		}
		return httpSrv.ListenAndServe()
	}, httpSrv, subSrv)
	if err != nil && err != http.ErrServerClosed {
		slog.Error("server exited with error", "err", err)
		os.Exit(1)
	}
}

// ListenAndServe returns as soon as Shutdown closes the listener. Keep main
// alive until both servers finish draining requests under one deadline.
func serveUntilShutdown(ctx context.Context, serve func() error, servers ...*http.Server) error {
	done := make(chan error, 1)
	go func() { done <- serve() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for _, srv := range servers {
		if srv != nil {
			wg.Go(func() {
				if err := srv.Shutdown(shutdownCtx); err != nil {
					slog.Warn("HTTP shutdown failed", "addr", srv.Addr, "err", err)
				}
			})
		}
	}
	wg.Wait()
	return <-done
}

func validateTLSOptions(cert, key string) (bool, error) {
	certProvided := cert != ""
	keyProvided := key != ""
	if certProvided != keyProvided {
		return false, errors.New("-tls-cert and -tls-key must be provided together")
	}
	return certProvided, nil
}
