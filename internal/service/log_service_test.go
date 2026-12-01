package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"panel/internal/domain"
)

type mockLogReader struct {
	accessPath string
	errorPath  string
	lines      []string
}

func (m *mockLogReader) GetLogPaths() (string, string) {
	return m.accessPath, m.errorPath
}

func (m *mockLogReader) ReadLastLinesFiltered(filePath string, maxLines int, filter domain.LogFilter) ([]string, error) {
	return m.lines, nil
}

func (m *mockLogReader) ParseAccessLog(line string) *domain.AccessLogEntry {
	return &domain.AccessLogEntry{
		Time: "2026/09/20 12:00:00",
		Raw:  line,
	}
}

func (m *mockLogReader) ParseErrorLog(line string) *domain.ErrorLogEntry {
	return &domain.ErrorLogEntry{
		Time: "2026/09/20 12:00:00",
		Raw:  line,
	}
}

func TestLogService_GetRecentLogs(t *testing.T) {
	reader := &mockLogReader{
		accessPath: "/var/log/xray/access.log",
		errorPath:  "/var/log/xray/error.log",
		lines:      []string{"log line 1", "log line 2"},
	}

	svc := NewLogService(reader)

	resp, err := svc.GetRecentLogs(context.Background(), "access", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if resp.Type != "access" {
		t.Errorf("expected type 'access', got %s", resp.Type)
	}
	if len(resp.Lines) != 2 {
		t.Errorf("expected 2 lines, got %d", len(resp.Lines))
	}
	if len(resp.Access) != 2 {
		t.Errorf("expected 2 access entries, got %d", len(resp.Access))
	}
}

func TestLogService_RejectsPathTraversalAndOutOfBoundsPaths(t *testing.T) {
	ctx := context.Background()
	for _, badPath := range []string{
		"/etc/shadow",
		"/var/log/xray/../../etc/passwd",
		"../../../etc/passwd",
	} {
		reader := &mockLogReader{
			accessPath: badPath,
			errorPath:  badPath,
			lines:      []string{"secret"},
		}
		svc := NewLogService(reader)
		if _, err := svc.GetRecentLogs(ctx, "access", 10); err == nil {
			t.Fatalf("expected GetRecentLogs to reject unsafe path %q", badPath)
		}
		if err := svc.ClearLogs(ctx, "access"); err == nil {
			t.Fatalf("expected ClearLogs to reject unsafe path %q", badPath)
		}
	}
}

func TestLogService_RelativePathAndAllowedRootsAndSymlinkEscape(t *testing.T) {
	ctx := context.Background()

	// 1. Relative log path resolves against filepath.Dir(configPath)
	baseDir := t.TempDir()
	cfgPath := filepath.Join(baseDir, "config.json")
	relLog := filepath.Join("logs", "access.log")
	fullRelLog := filepath.Join(baseDir, relLog)
	if err := os.MkdirAll(filepath.Dir(fullRelLog), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(fullRelLog, []byte("ok line\n"), 0o600); err != nil {
		t.Fatalf("write log failed: %v", err)
	}

	reader := &mockLogReader{
		accessPath: relLog,
		lines:      []string{"ok line"},
	}
	svc := NewLogService(reader).WithConfigPath(cfgPath)
	resp, err := svc.GetRecentLogs(ctx, "access", 10)
	if err != nil {
		t.Fatalf("expected relative log path under config dir to succeed, got %v", err)
	}
	if len(resp.Lines) != 1 || resp.Lines[0] != "ok line" {
		t.Fatalf("unexpected lines: %+v", resp.Lines)
	}
	if err := svc.ClearLogs(ctx, "access"); err != nil {
		t.Fatalf("expected ClearLogs on allowed relative path to succeed, got %v", err)
	}

	// 2. PANEL_ALLOWED_LOG_DIRS allows custom directory outside configDir
	customDir := filepath.Join(baseDir, "custom-allowed")
	if err := os.MkdirAll(customDir, 0o755); err != nil {
		t.Fatalf("mkdir customDir failed: %v", err)
	}
	// Use a directory outside TempDir? TempDir is already allowed via os.TempDir(), so test symlink escape to outside TempDir or test non-TempDir rejection.
	t.Setenv("PANEL_ALLOWED_LOG_DIRS", customDir)
	customReader := &mockLogReader{accessPath: filepath.Join(customDir, "x.log"), lines: []string{"custom"}}
	if _, err := NewLogService(customReader).GetRecentLogs(ctx, "access", 10); err != nil {
		t.Fatalf("expected PANEL_ALLOWED_LOG_DIRS path to succeed, got %v", err)
	}

	// 3. Symlink inside allowed dir pointing outside allowed dirs must be rejected
	outsideDir := t.TempDir()
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatalf("write outside file failed: %v", err)
	}
	// Use a dedicated isolated config dir (not inside TempDir? Wait: TempDir itself IS in allowedRoots, so symlink pointing to a path outside TempDir—e.g., C:\Windows\win.ini or /etc/hosts)
	escapeTarget := "/etc/hosts"
	if _, statErr := os.Stat(escapeTarget); statErr != nil {
		escapeTarget = filepath.Join(os.Getenv("SystemRoot"), "win.ini")
	}
	if _, statErr := os.Stat(escapeTarget); statErr == nil {
		symlinkPath := filepath.Join(baseDir, "escape.log")
		if symErr := os.Symlink(escapeTarget, symlinkPath); symErr == nil {
			escapeSvc := NewLogService(&mockLogReader{accessPath: symlinkPath}).WithConfigPath(cfgPath)
			if _, err := escapeSvc.GetRecentLogs(ctx, "access", 10); err == nil {
				t.Fatalf("expected symlink escaping allowed roots to %q to be rejected", escapeTarget)
			}
			if err := escapeSvc.ClearLogs(ctx, "access"); err == nil {
				t.Fatalf("expected ClearLogs on escaping symlink to %q to be rejected", escapeTarget)
			}
		}
	}
}


