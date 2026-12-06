package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"panel/internal/agent"
	"panel/internal/pkg/logger"
	"panel/internal/pkg/safego"
	"panel/internal/xrayrpc"
)

// Version can be overridden at build time via -ldflags "-X 'main.Version=...'".
var Version = "v2.11.1"

type agentConfig struct {
	masterURL     string
	token         string
	xrayBin       string
	xrayConfig    string
	xrayGRPC      string
	xrayService   string
	xrayAssetsDir string
	spoolDir      string
	interval      time.Duration
	logLevel      string
	logJSON       bool
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envDurationOrDefault(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			return d
		}
	}
	return fallback
}

func parseAgentFlags(args []string, stdout, stderr io.Writer) (agentConfig, bool, error) {
	if stdout == nil {
		stdout = os.Stdout
	}
	if stderr == nil {
		stderr = os.Stderr
	}

	var cfg agentConfig
	fs := flag.NewFlagSet("xray-agent", flag.ContinueOnError)
	fs.SetOutput(stderr)

	showVersion := fs.Bool("v", false, "Show version information")
	showVersionLong := fs.Bool("version", false, "Show version information")
	fs.StringVar(&cfg.masterURL, "master-url", envOrDefault("MASTER_URL", ""), "Master panel base URL (e.g. https://panel.example.com)")
	fs.StringVar(&cfg.token, "token", envOrDefault("AGENT_TOKEN", ""), "Node Bearer token")
	fs.StringVar(&cfg.xrayBin, "xray-bin", envOrDefault("XRAY_BIN", "xray"), "Path to xray binary")
	fs.StringVar(&cfg.xrayConfig, "xray-config", envOrDefault("XRAY_CONFIG", "/usr/local/etc/xray/config.json"), "Path to xray config.json")
	fs.StringVar(&cfg.xrayGRPC, "xray-grpc", envOrDefault("XRAY_GRPC", "127.0.0.1:8080"), "Local xray gRPC API address (must match remote compiled Xray API inbound 127.0.0.1:8080)")
	fs.StringVar(&cfg.xrayService, "xray-service", envOrDefault("XRAY_SERVICE", "xray"), "Systemd service name for xray")
	fs.StringVar(&cfg.xrayAssetsDir, "xray-assets-dir", envOrDefault("XRAY_ASSETS_DIR", "/usr/local/share/xray"), "Directory for xray geoip.dat and geosite.dat")
	fs.StringVar(&cfg.spoolDir, "spool-dir", envOrDefault("SPOOL_DIR", "/var/lib/xray-agent"), "Directory for pending traffic batch spool")
	fs.DurationVar(&cfg.interval, "interval", envDurationOrDefault("SYNC_INTERVAL", 60*time.Second), "Heartbeat sync interval")
	fs.StringVar(&cfg.logLevel, "log-level", envOrDefault("LOG_LEVEL", "info"), "Log level (debug, info, warn, error)")
	fs.BoolVar(&cfg.logJSON, "log-json", false, "Output structured JSON logs")

	if err := fs.Parse(args); err != nil {
		return cfg, false, err
	}

	if *showVersion || *showVersionLong {
		_, _ = fmt.Fprintf(stdout, "xray-agent %s\n", Version)
		return cfg, true, nil
	}

	return cfg, false, nil
}

func main() {
	defer safego.Recover("xray-agent", func(_ any, _ []byte) {
		os.Exit(1)
	})

	cfg, showVersion, err := parseAgentFlags(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		os.Exit(2)
	}
	if showVersion {
		return
	}

	logger.Init(cfg.logLevel, cfg.logJSON)

	client, err := agent.NewClient(cfg.masterURL, cfg.token, nil)
	if err != nil {
		slog.Error("Failed to initialize agent client", slog.String("error", err.Error()))
		os.Exit(1)
	}

	spool, err := agent.NewSpool(cfg.spoolDir)
	if err != nil {
		slog.Error("Failed to initialize traffic spool", slog.String("error", err.Error()))
		os.Exit(1)
	}

	quotaStore, err := agent.NewQuotaStore(cfg.spoolDir)
	if err != nil {
		slog.Error("Failed to initialize quota store", slog.String("error", err.Error()))
		os.Exit(1)
	}

	syncStateStore, err := agent.NewSyncStateStore(cfg.spoolDir)
	if err != nil {
		slog.Error("Failed to initialize sync state store", slog.String("error", err.Error()))
		os.Exit(1)
	}

	grpcClient := xrayrpc.NewGRPCClient(cfg.xrayGRPC)
	defer func() {
		if closeErr := grpcClient.Close(); closeErr != nil {
			slog.Warn("Failed to close xray gRPC client", slog.String("error", closeErr.Error()))
		}
	}()

	grpcAdapter, err := agent.NewXrayGRPCAdapter(grpcClient)
	if err != nil {
		slog.Error("Failed to initialize xray gRPC adapter", slog.String("error", err.Error()))
		os.Exit(1)
	}

	cfgMgr, err := agent.NewConfigManager(agent.ConfigManagerConfig{
		XrayBin:     cfg.xrayBin,
		ConfigPath:  cfg.xrayConfig,
		ServiceName: cfg.xrayService,
		GRPCAddr:    cfg.xrayGRPC,
	}, agent.OSCommandRunner{}, grpcAdapter)
	if err != nil {
		slog.Error("Failed to initialize config manager", slog.String("error", err.Error()))
		os.Exit(1)
	}

	userSync, err := agent.NewUserSyncer(grpcAdapter)
	if err != nil {
		slog.Error("Failed to initialize user syncer", slog.String("error", err.Error()))
		os.Exit(1)
	}

	geoUpdater, err := agent.NewHTTPGeoDataUpdater(agent.HTTPGeoDataUpdaterConfig{
		AssetsDir: cfg.xrayAssetsDir,
	}, cfgMgr)
	if err != nil {
		slog.Error("Failed to initialize geodata updater", slog.String("error", err.Error()))
		os.Exit(1)
	}

	runner, err := agent.NewRunner(
		agent.RunnerConfig{
			AgentVersion: Version,
			Interval:     cfg.interval,
		},
		client,
		spool,
		cfgMgr,
		userSync,
		grpcAdapter,
		agent.NewMetricsCollector(),
	)
	if err != nil {
		slog.Error("Failed to initialize agent runner", slog.String("error", err.Error()))
		os.Exit(1)
	}
	runner.WithQuotaStore(quotaStore).
		WithSyncStateStore(syncStateStore).
		WithLogCollector(agent.NewJournalctlLogCollector(agent.OSCommandRunner{})).
		WithGeoDataUpdater(geoUpdater).
		WithSelfUpdater(agent.NewSelfUpdater(Version)).
		WithRTTProber(agent.NewRTTProber()).
		WithRestartHook(func() {
			agent.ScheduleSelfSIGTERM(1 * time.Second)
		})

	slog.Info("Starting xray-panel thin agent",
		slog.String("version", Version),
		slog.String("xray_grpc", cfg.xrayGRPC),
		slog.String("xray_config", cfg.xrayConfig),
		slog.Duration("interval", cfg.interval),
	)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := runner.Run(ctx); err != nil {
		slog.Error("Agent runner exited with error", slog.String("error", err.Error()))
		os.Exit(1)
	}
	slog.Info("Agent stopped cleanly")
}
