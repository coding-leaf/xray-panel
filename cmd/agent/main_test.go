package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
	"time"
)

func TestParseAgentFlags_Version(t *testing.T) {
	origVersion := Version
	Version = "v2.8.2-test"
	t.Cleanup(func() {
		Version = origVersion
	})

	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "short -v", args: []string{"-v"}},
		{name: "long -version", args: []string{"-version"}},
		{name: "double-dash --version", args: []string{"--version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			_, showVersion, err := parseAgentFlags(tc.args, &stdout, &stderr)
			if err != nil {
				t.Fatalf("parseAgentFlags(%v) unexpected error: %v", tc.args, err)
			}
			if !showVersion {
				t.Fatalf("parseAgentFlags(%v) showVersion = false, want true", tc.args)
			}
			want := "xray-agent v2.8.2-test\n"
			if stdout.String() != want {
				t.Fatalf("stdout = %q, want %q", stdout.String(), want)
			}
		})
	}
}

func TestParseAgentFlags_HelpAndDefaults(t *testing.T) {
	var stdout, stderr bytes.Buffer
	_, showVersion, err := parseAgentFlags([]string{"--help"}, &stdout, &stderr)
	if !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("parseAgentFlags(--help) error = %v, want flag.ErrHelp", err)
	}
	if showVersion {
		t.Fatalf("parseAgentFlags(--help) showVersion = true, want false")
	}
	if !strings.Contains(stderr.String(), "-version") {
		t.Fatalf("usage output missing -version flag: %s", stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	cfg, showVersion, err := parseAgentFlags([]string{
		"-master-url", "https://panel.example.test",
		"-token", "tok-123",
		"-interval", "30s",
	}, &stdout, &stderr)
	if err != nil {
		t.Fatalf("parseAgentFlags(valid) unexpected error: %v", err)
	}
	if showVersion {
		t.Fatalf("parseAgentFlags(valid) showVersion = true, want false")
	}
	if cfg.masterURL != "https://panel.example.test" || cfg.token != "tok-123" || cfg.interval != 30*time.Second {
		t.Fatalf("unexpected parsed cfg: %+v", cfg)
	}
}
