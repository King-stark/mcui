package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hurried9326/mcui/internal/agent/api"
	"github.com/hurried9326/mcui/internal/agent/config"
	"github.com/hurried9326/mcui/internal/agent/core"
	"github.com/hurried9326/mcui/internal/agent/core/mita"
	"github.com/hurried9326/mcui/internal/agent/core/singbox"
	"github.com/hurried9326/mcui/internal/agent/core/tsubasa"
	"github.com/hurried9326/mcui/internal/agent/core/xray"
	"github.com/hurried9326/mcui/internal/agent/tunnel"
)

func main() {
	var (
		cfgPath         = flag.String("config", "/etc/mcui-agent/agent.json", "Path to agent JSON configuration")
		masterURL       = flag.String("master", "", "Master base URL (overrides config)")
		enrollToken     = flag.String("enroll-token", "", "One-time enrollment token (prefer config file, MCUI_ENROLL_TOKEN, or -enroll-token-file)")
		enrollTokenFile = flag.String("enroll-token-file", "", "Path to 0600 file containing enrollment token (or '-' for stdin)")
		nodeToken       = flag.String("token", "", "Persistent node token (prefer config file, MCUI_NODE_TOKEN, or -token-file)")
		nodeTokenFile   = flag.String("token-file", "", "Path to 0600 file containing node token (or '-' for stdin)")
		dataDir         = flag.String("data-dir", "", "Agent data directory")
		insecureTLS     = flag.Bool("insecure", false, "Skip TLS verification when connecting to Master")
		version         = flag.Bool("version", false, "Print version and exit")
	)
	flag.Parse()
	if *version {
		fmt.Println(tunnel.AgentVersion)
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Error("failed to read config", "path", *cfgPath, "err", err)
			os.Exit(1)
		}
		cfg = &config.Config{DataDir: "/var/lib/mcui-agent"}
	}

	if *masterURL != "" {
		cfg.MasterURL = *masterURL
	}
	if v := strings.TrimSpace(os.Getenv("MCUI_ENROLL_TOKEN")); v != "" {
		cfg.EnrollToken = v
	}
	if *enrollTokenFile != "" {
		tok, rerr := readTokenFromSource(*enrollTokenFile)
		if rerr != nil {
			slog.Error("failed to read enroll-token-file", "err", rerr)
			os.Exit(1)
		}
		cfg.EnrollToken = tok
	}
	if *enrollToken != "" {
		slog.Warn("passing -enroll-token on the command line exposes the token in process listings; prefer agent.json, MCUI_ENROLL_TOKEN, or -enroll-token-file")
		cfg.EnrollToken = *enrollToken
	}
	if v := strings.TrimSpace(os.Getenv("MCUI_NODE_TOKEN")); v != "" {
		cfg.NodeToken = v
	}
	if *nodeTokenFile != "" {
		tok, rerr := readTokenFromSource(*nodeTokenFile)
		if rerr != nil {
			slog.Error("failed to read token-file", "err", rerr)
			os.Exit(1)
		}
		cfg.NodeToken = tok
	}
	if *nodeToken != "" {
		slog.Warn("passing -token on the command line exposes the token in process listings; prefer agent.json, MCUI_NODE_TOKEN, or -token-file")
		cfg.NodeToken = *nodeToken
	}
	if *dataDir != "" {
		cfg.DataDir = *dataDir
	}
	if *insecureTLS {
		cfg.InsecureTLS = true
	}

	if cfg.MasterURL == "" {
		slog.Error("master URL is required (--master or config.masterUrl)")
		os.Exit(1)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		slog.Error("failed to create data directory", "dir", cfg.DataDir, "err", err)
		os.Exit(1)
	}
	_ = os.Chmod(cfg.DataDir, 0o700)

	xrayDrv := xray.NewDriver(cfg.DataDir)
	cores := core.NewManager(xrayDrv, singbox.NewDriver(cfg.DataDir), mita.NewDriver(cfg.DataDir), tsubasa.NewDriver(cfg.DataDir))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Restore any previously applied LKG core configurations immediately on boot
	// so existing proxy traffic works even before Master comes online.
	cores.RestoreAll(ctx)
	portHops := api.NewPortHopManager(filepath.Join(cfg.DataDir, "port-hops.lkg.json"))
	if err := portHops.Restore(ctx, cores); err != nil {
		slog.Warn("failed to restore Hysteria 2 port-hop rules", "err", err)
	}
	defer func() {
		_ = portHops.ClearActive(context.Background())
		cores.StopAll(context.Background())
	}()

	client := tunnel.NewClient(*cfgPath, cfg, cores)
	client.SetPortHopManager(portHops)
	if err := client.RunLoop(ctx); err != nil {
		slog.Error("agent exited with error", "err", err)
		os.Exit(1)
	}
}

func readTokenFromSource(src string) (string, error) {
	var raw []byte
	var err error
	if src == "-" {
		raw, err = io.ReadAll(io.LimitReader(os.Stdin, 4096))
	} else {
		raw, err = os.ReadFile(src)
	}
	if err != nil {
		return "", err
	}
	tok := strings.TrimSpace(string(raw))
	if tok == "" {
		return "", fmt.Errorf("empty token in %q", src)
	}
	return tok, nil
}
