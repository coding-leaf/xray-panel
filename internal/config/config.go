package config

import (
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

type Config struct {
	ListenHost     string
	ListenPort     string
	XrayGRPCAddr   string
	XrayConfigPath string
	XrayBinPath    string
	XrayGeoDataDir string
	DBPath         string
	JWTSecret      string
	LogLevel       string
	LogJSON        bool
	ServiceName    string
	PublicURL      string
	CORSOrigins    []string

	XrayConfigPathExplicit bool
	XrayBinPathExplicit    bool
	ServiceNameExplicit    bool
	XrayGeoDataDirExplicit bool

	// 面板版本元数据
	PanelVersion string
	Commit       string
	BuildTime    string
}

var validServiceNamePattern = regexp.MustCompile(`^[a-zA-Z0-9@_.:-]+$`)

var exitFunc = os.Exit

func Load(version, commit, buildTime string) *Config {
	return LoadWithFlagSet(flag.CommandLine, os.Args[1:], version, commit, buildTime)
}

func LoadWithFlagSet(fs *flag.FlagSet, args []string, version, commit, buildTime string) *Config {
	cfg := &Config{
		Commit:    commit,
		BuildTime: buildTime,
	}

	defaultBin := detectDefaultXrayBin()
	defaultConfig := detectDefaultXrayConfig()

	showVersion := fs.Bool("v", false, "Show version information")
	showVersionLong := fs.Bool("version", false, "Show version information")

	defaultHost := strings.TrimSpace(getEnv("PANEL_HOST", "127.0.0.1"))
	if defaultHost == "" {
		defaultHost = "127.0.0.1"
	}

	fs.StringVar(&cfg.ListenHost, "host", defaultHost, "Panel listen host (default 127.0.0.1; use 0.0.0.0 or :: for external access)")
	fs.StringVar(&cfg.ListenPort, "port", getEnv("PANEL_PORT", "9000"), "Panel listen port")
	fs.StringVar(&cfg.XrayGRPCAddr, "xray-grpc", getEnv("XRAY_GRPC_ADDR", "127.0.0.1:8080"), "Xray API gRPC listen address")
	fs.StringVar(&cfg.XrayConfigPath, "xray-config", getEnv("XRAY_CONFIG_PATH", defaultConfig), "Path to xray config.json")
	fs.StringVar(&cfg.XrayBinPath, "xray-bin", getEnv("XRAY_BIN_PATH", defaultBin), "Path to xray binary")
	fs.StringVar(&cfg.XrayGeoDataDir, "xray-geodata-dir", getEnv("XRAY_GEODATA_DIR", ""), "Path to directory containing geoip.dat and geosite.dat")
	fs.StringVar(&cfg.DBPath, "db", getEnv("DB_PATH", "data/panel.db"), "Path to SQLite database")
	fs.StringVar(&cfg.JWTSecret, "jwt-secret", getEnv("PANEL_JWT_SECRET", getEnv("JWT_SECRET", "")), "JWT secret key (leave empty to auto-generate and persist in database)")
	fs.StringVar(&cfg.LogLevel, "log-level", getEnv("LOG_LEVEL", "info"), "Log level (debug, info, warn, error)")
	fs.BoolVar(&cfg.LogJSON, "log-json", false, "Log in JSON format")
	fs.StringVar(&cfg.ServiceName, "service", getEnv("SERVICE_NAME", "xray"), "Xray systemd service name")
	fs.StringVar(&cfg.PublicURL, "public-url", getEnv("PUBLIC_URL", "http://127.0.0.1:9000"), "Public panel URL for subscription links")
	var rawCORSOrigins string
	fs.StringVar(&rawCORSOrigins, "cors-origins", getEnv("PANEL_CORS_ORIGINS", ""), "Comma-separated allowed CORS origins (default empty: strict same-origin; wildcard * is ignored)")
	fs.StringVar(&cfg.PanelVersion, "panel-version", getEnv("PANEL_VERSION", version), "Panel version override")

	_ = fs.Parse(args)

	visitedFlags := make(map[string]bool)
	fs.Visit(func(f *flag.Flag) {
		visitedFlags[f.Name] = true
	})
	cfg.XrayConfigPathExplicit = strings.TrimSpace(os.Getenv("XRAY_CONFIG_PATH")) != "" || visitedFlags["xray-config"]
	cfg.XrayBinPathExplicit = strings.TrimSpace(os.Getenv("XRAY_BIN_PATH")) != "" || visitedFlags["xray-bin"]
	cfg.ServiceNameExplicit = strings.TrimSpace(os.Getenv("SERVICE_NAME")) != "" || visitedFlags["service"]
	cfg.XrayGeoDataDirExplicit = strings.TrimSpace(os.Getenv("XRAY_GEODATA_DIR")) != "" || visitedFlags["xray-geodata-dir"]

	cfg.ListenHost = strings.TrimSpace(cfg.ListenHost)
	cfg.ListenPort = strings.TrimSpace(cfg.ListenPort)
	cfg.XrayConfigPath = strings.TrimSpace(cfg.XrayConfigPath)
	cfg.XrayBinPath = strings.TrimSpace(cfg.XrayBinPath)
	cfg.ServiceName = strings.TrimSpace(cfg.ServiceName)
	cfg.XrayGeoDataDir = strings.TrimSpace(cfg.XrayGeoDataDir)
	cfg.CORSOrigins = parseCORSOrigins(rawCORSOrigins)

	if *showVersion || *showVersionLong {
		fmt.Printf("Xray Decoupled Panel %s (Commit: %s, Built: %s)\n", cfg.PanelVersion, cfg.Commit, cfg.BuildTime)
		exitFunc(0)
	}

	return cfg
}

// ListenAddr returns the normalized host:port listen address using net.JoinHostPort.
func (c *Config) ListenAddr() string {
	host := strings.TrimSpace(c.ListenHost)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = strings.TrimSpace(host[1 : len(host)-1])
	}
	port := strings.TrimSpace(c.ListenPort)
	return net.JoinHostPort(host, port)
}

func detectDefaultXrayBin() string {
	if runtime.GOOS == "windows" {
		for _, p := range []string{"xray.exe", "../xray-core/xray.exe", "xray-core/xray.exe"} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
		return "xray.exe"
	}
	for _, p := range []string{"/usr/local/bin/xray", "/usr/bin/xray"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if lp, err := exec.LookPath("xray"); err == nil {
		return lp
	}
	return "/usr/local/bin/xray"
}

func detectDefaultXrayConfig() string {
	for _, p := range []string{
		"/usr/local/etc/xray/config.json",
		"/etc/xray/config.json",
		"config.json",
		"../server-configs/xray/config.json",
		"server-configs/xray/config.json",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if runtime.GOOS == "linux" {
		return "/usr/local/etc/xray/config.json"
	}
	return "config.json"
}

func getEnv(key, defaultVal string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return defaultVal
}

func parseCORSOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	seen := make(map[string]struct{}, len(parts))
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		origin := strings.TrimRight(strings.TrimSpace(part), "/")
		if origin == "" {
			continue
		}
		if origin == "*" {
			slog.Warn("Ignoring wildcard CORS origin; configure explicit origins instead", slog.String("origin", origin))
			continue
		}
		if _, dup := seen[origin]; dup {
			continue
		}
		seen[origin] = struct{}{}
		origins = append(origins, origin)
	}
	if len(origins) == 0 {
		return nil
	}
	return origins
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

func isValidServiceName(name string) bool {
	return name != "" && !strings.Contains(name, "..") && validServiceNamePattern.MatchString(name)
}

// ApplyLegacyCorePaths 在启动阶段一次性兼容旧版本持久化在数据库 settings 表中的核心路径配置。
// 若对应项已通过 CLI 参数或环境变量显式指定，则始终以 CLI/Env 为准；否则对非空旧配置做合法性校验与 filepath.Clean 归一化后生效并告警提示迁移。
func ApplyLegacyCorePaths(cfg *Config, dbSettings map[string]string) []string {
	if cfg == nil || len(dbSettings) == 0 {
		return nil
	}

	var legacyKeys []string

	applyPath := func(key string, explicit bool, target *string) {
		if explicit {
			return
		}
		rawOrig := dbSettings[key]
		if hasControlChars(rawOrig) {
			slog.Warn("Ignoring invalid legacy DB core path setting containing control characters",
				slog.String("key", key))
			return
		}
		raw := strings.TrimSpace(rawOrig)
		if raw == "" {
			return
		}
		*target = filepath.Clean(raw)
		legacyKeys = append(legacyKeys, key)
	}

	applyPath("xray_config_path", cfg.XrayConfigPathExplicit, &cfg.XrayConfigPath)
	applyPath("xray_bin_path", cfg.XrayBinPathExplicit, &cfg.XrayBinPath)
	if !cfg.ServiceNameExplicit {
		rawOrig := dbSettings["xray_service_name"]
		if hasControlChars(rawOrig) {
			slog.Warn("Ignoring invalid legacy DB xray_service_name setting",
				slog.String("key", "xray_service_name"))
		} else if raw := strings.TrimSpace(rawOrig); raw != "" {
			if !isValidServiceName(raw) {
				slog.Warn("Ignoring invalid legacy DB xray_service_name setting",
					slog.String("key", "xray_service_name"))
			} else {
				cfg.ServiceName = raw
				legacyKeys = append(legacyKeys, "xray_service_name")
			}
		}
	}
	applyPath("xray_geodata_dir", cfg.XrayGeoDataDirExplicit, &cfg.XrayGeoDataDir)

	if len(legacyKeys) > 0 {
		slog.Warn("Loaded legacy core path settings from database; runtime modification is disabled, please migrate to CLI flags or environment variables",
			slog.Any("legacy_path_keys", legacyKeys))
	}
	return legacyKeys
}

