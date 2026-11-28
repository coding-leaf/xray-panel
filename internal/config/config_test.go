package config

import (
	"bytes"
	"flag"
	"log/slog"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestConfig_PanelVersion_Default(t *testing.T) {
	os.Unsetenv("PANEL_VERSION")
	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{}, "v2.6.6", "commit-abc", "2026-10-15")

	if cfg.PanelVersion != "v2.6.6" {
		t.Fatalf("expected PanelVersion v2.6.6, got %s", cfg.PanelVersion)
	}
	if cfg.Commit != "commit-abc" {
		t.Fatalf("expected Commit commit-abc, got %s", cfg.Commit)
	}
	if cfg.BuildTime != "2026-10-15" {
		t.Fatalf("expected BuildTime 2026-10-15, got %s", cfg.BuildTime)
	}
}

func TestConfig_PanelVersion_EnvOverride(t *testing.T) {
	os.Setenv("PANEL_VERSION", "v2.7.0-beta")
	defer os.Unsetenv("PANEL_VERSION")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{}, "v2.6.6", "dev", "unknown")

	if cfg.PanelVersion != "v2.7.0-beta" {
		t.Fatalf("expected PanelVersion v2.7.0-beta from env, got %s", cfg.PanelVersion)
	}
}

func TestConfig_PanelVersion_FlagOverride(t *testing.T) {
	os.Setenv("PANEL_VERSION", "v2.7.0-beta")
	defer os.Unsetenv("PANEL_VERSION")

	fs := flag.NewFlagSet("test", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{"-panel-version", "v2.8.0-custom"}, "v2.6.6", "dev", "unknown")

	if cfg.PanelVersion != "v2.8.0-custom" {
		t.Fatalf("expected PanelVersion v2.8.0-custom from flag override, got %s", cfg.PanelVersion)
	}
}

func TestConfig_Load_CommandLineIntegration(t *testing.T) {
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	os.Args = []string{"panel"}

	// Reset flag.CommandLine to isolate test
	flag.CommandLine = flag.NewFlagSet(os.Args[0], flag.ContinueOnError)
	os.Setenv("PANEL_VERSION", "v2.9.0-env")
	defer os.Unsetenv("PANEL_VERSION")

	cfg := Load("v2.6.6", "test-commit", "test-time")
	if cfg.PanelVersion != "v2.9.0-env" {
		t.Fatalf("expected PanelVersion v2.9.0-env, got %s", cfg.PanelVersion)
	}
	if cfg.Commit != "test-commit" {
		t.Fatalf("expected Commit test-commit, got %s", cfg.Commit)
	}
	if cfg.BuildTime != "test-time" {
		t.Fatalf("expected BuildTime test-time, got %s", cfg.BuildTime)
	}
}

func TestConfig_VersionFlag_Output(t *testing.T) {
	oldExit := exitFunc
	defer func() { exitFunc = oldExit }()

	var exitedCode int
	exitCalled := false
	exitFunc = func(code int) {
		exitCalled = true
		exitedCode = code
	}

	fs := flag.NewFlagSet("test-v", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{"-panel-version", "v2.9.9-override", "-v"}, "v2.6.6", "dev", "unknown")

	if !exitCalled {
		t.Fatalf("expected exitFunc to be called when -v is passed")
	}
	if exitedCode != 0 {
		t.Fatalf("expected exit code 0, got %d", exitedCode)
	}
	if cfg.PanelVersion != "v2.9.9-override" {
		t.Fatalf("expected PanelVersion v2.9.9-override, got %s", cfg.PanelVersion)
	}
}

func TestConfig_ListenHost_Default(t *testing.T) {
	t.Setenv("PANEL_HOST", "")
	t.Setenv("PANEL_PORT", "")
	_ = os.Unsetenv("PANEL_HOST")
	_ = os.Unsetenv("PANEL_PORT")

	fs := flag.NewFlagSet("test-host-default", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")

	if cfg.ListenHost != "127.0.0.1" {
		t.Fatalf("expected default ListenHost 127.0.0.1, got %q", cfg.ListenHost)
	}
	if cfg.ListenPort != "9000" {
		t.Fatalf("expected default ListenPort 9000, got %q", cfg.ListenPort)
	}
	if got := cfg.ListenAddr(); got != "127.0.0.1:9000" {
		t.Fatalf("expected ListenAddr 127.0.0.1:9000, got %q", got)
	}
}

func TestConfig_ListenHost_EnvOverride(t *testing.T) {
	t.Setenv("PANEL_HOST", "0.0.0.0")
	t.Setenv("PANEL_PORT", "9090")

	fs := flag.NewFlagSet("test-host-env", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")

	if cfg.ListenHost != "0.0.0.0" {
		t.Fatalf("expected ListenHost 0.0.0.0 from env, got %q", cfg.ListenHost)
	}
	if got := cfg.ListenAddr(); got != "0.0.0.0:9090" {
		t.Fatalf("expected ListenAddr 0.0.0.0:9090, got %q", got)
	}
}

func TestConfig_ListenHost_FlagOverride(t *testing.T) {
	t.Setenv("PANEL_HOST", "0.0.0.0")
	t.Setenv("PANEL_PORT", "9090")

	fs := flag.NewFlagSet("test-host-flag", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{"-host", "::1", "-port", "9443"}, "v2.8.0", "dev", "unknown")

	if cfg.ListenHost != "::1" {
		t.Fatalf("expected ListenHost ::1 from flag override, got %q", cfg.ListenHost)
	}
	if cfg.ListenPort != "9443" {
		t.Fatalf("expected ListenPort 9443 from flag override, got %q", cfg.ListenPort)
	}
	if got := cfg.ListenAddr(); got != "[::1]:9443" {
		t.Fatalf("expected ListenAddr [::1]:9443, got %q", got)
	}
}

func TestConfig_ListenHost_EmptyEnvFallback(t *testing.T) {
	t.Setenv("PANEL_HOST", "")

	fs := flag.NewFlagSet("test-host-empty-env", flag.ContinueOnError)
	cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")

	if cfg.ListenHost != "127.0.0.1" {
		t.Fatalf("expected empty PANEL_HOST to fall back to 127.0.0.1, got %q", cfg.ListenHost)
	}
}

func TestConfig_ListenHost_WhitespaceEnvFallbackAndTrim(t *testing.T) {
	t.Run("whitespace-only env falls back to loopback", func(t *testing.T) {
		t.Setenv("PANEL_HOST", "   ")
		fs := flag.NewFlagSet("test-host-ws-empty", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")
		if cfg.ListenHost != "127.0.0.1" {
			t.Fatalf("expected whitespace-only PANEL_HOST to fall back to 127.0.0.1, got %q", cfg.ListenHost)
		}
	})

	t.Run("whitespace-padded env is trimmed", func(t *testing.T) {
		t.Setenv("PANEL_HOST", "  0.0.0.0  ")
		t.Setenv("PANEL_PORT", "  9001  ")
		fs := flag.NewFlagSet("test-host-ws-pad", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")
		if cfg.ListenHost != "0.0.0.0" {
			t.Fatalf("expected trimmed ListenHost 0.0.0.0, got %q", cfg.ListenHost)
		}
		if got := cfg.ListenAddr(); got != "0.0.0.0:9001" {
			t.Fatalf("expected ListenAddr 0.0.0.0:9001, got %q", got)
		}
	})

	t.Run("explicit empty -host flag binds wildcard", func(t *testing.T) {
		t.Setenv("PANEL_HOST", "127.0.0.1")
		fs := flag.NewFlagSet("test-host-explicit-empty", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{"-host", ""}, "v2.8.0", "dev", "unknown")
		if cfg.ListenHost != "" {
			t.Fatalf("expected explicit empty -host flag to produce empty ListenHost, got %q", cfg.ListenHost)
		}
		if got := cfg.ListenAddr(); got != ":9000" {
			t.Fatalf("expected ListenAddr :9000, got %q", got)
		}
	})
}

func TestConfig_ListenAddr_Formatting(t *testing.T) {
	cases := []struct {
		name string
		host string
		port string
		want string
	}{
		{name: "loopback ipv4", host: "127.0.0.1", port: "9000", want: "127.0.0.1:9000"},
		{name: "all ipv4", host: "0.0.0.0", port: "9000", want: "0.0.0.0:9000"},
		{name: "loopback ipv6", host: "::1", port: "9000", want: "[::1]:9000"},
		{name: "bracketed ipv6", host: "[::1]", port: "9000", want: "[::1]:9000"},
		{name: "all ipv6", host: "::", port: "9000", want: "[::]:9000"},
		{name: "hostname localhost", host: "localhost", port: "9000", want: "localhost:9000"},
		{name: "empty host wildcard", host: "", port: "9000", want: ":9000"},
		{name: "whitespace padded ipv4", host: "  127.0.0.1  ", port: " 9000 ", want: "127.0.0.1:9000"},
		{name: "whitespace padded bracketed ipv6", host: "  [::1]  ", port: " 8443 ", want: "[::1]:8443"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{
				ListenHost: tc.host,
				ListenPort: tc.port,
			}
			if got := cfg.ListenAddr(); got != tc.want {
				t.Fatalf("ListenAddr(%q, %q) = %q, want %q", tc.host, tc.port, got, tc.want)
			}
		})
	}
}

func TestConfig_CORSOrigins_ParsingAndWildcardRejection(t *testing.T) {
	t.Run("default empty when env unset", func(t *testing.T) {
		t.Setenv("PANEL_CORS_ORIGINS", "")
		_ = os.Unsetenv("PANEL_CORS_ORIGINS")

		fs := flag.NewFlagSet("test-cors-default", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")
		if len(cfg.CORSOrigins) != 0 {
			t.Fatalf("expected empty CORSOrigins by default, got %v", cfg.CORSOrigins)
		}
	})

	t.Run("env comma-separated origins trimmed and normalized", func(t *testing.T) {
		t.Setenv("PANEL_CORS_ORIGINS", " https://panel.example.com/ , , https://admin.example.com:8443/// , https://panel.example.com ")

		fs := flag.NewFlagSet("test-cors-env", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")
		want := []string{"https://panel.example.com", "https://admin.example.com:8443"}
		if !reflect.DeepEqual(cfg.CORSOrigins, want) {
			t.Fatalf("expected CORSOrigins %v, got %v", want, cfg.CORSOrigins)
		}
	})

	t.Run("flag overrides env", func(t *testing.T) {
		t.Setenv("PANEL_CORS_ORIGINS", "https://env.example.com")

		fs := flag.NewFlagSet("test-cors-flag", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{"-cors-origins", "https://flag.example.com/"}, "v2.8.0", "dev", "unknown")
		want := []string{"https://flag.example.com"}
		if !reflect.DeepEqual(cfg.CORSOrigins, want) {
			t.Fatalf("expected CORSOrigins %v, got %v", want, cfg.CORSOrigins)
		}
	})

	t.Run("wildcard asterisk is rejected and warned", func(t *testing.T) {
		var logBuf bytes.Buffer
		prevLogger := slog.Default()
		slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
		t.Cleanup(func() { slog.SetDefault(prevLogger) })

		t.Setenv("PANEL_CORS_ORIGINS", " * , https://allowed.example.com/ , * ")
		fs := flag.NewFlagSet("test-cors-wildcard", flag.ContinueOnError)
		cfg := LoadWithFlagSet(fs, []string{}, "v2.8.0", "dev", "unknown")

		want := []string{"https://allowed.example.com"}
		if !reflect.DeepEqual(cfg.CORSOrigins, want) {
			t.Fatalf("expected wildcard stripped to %v, got %v", want, cfg.CORSOrigins)
		}
		if !strings.Contains(logBuf.String(), "WARN") {
			t.Fatalf("expected slog.Warn when wildcard '*' is passed, got logs: %q", logBuf.String())
		}
	})
}
