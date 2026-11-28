package repository

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"panel/internal/domain"

	"golang.org/x/crypto/bcrypt"
)

func TestInitSQLite_PragmasAndSingleConn(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "panel.db")
	db, err := InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	if got := sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("expected MaxOpenConnections=1, got %d", got)
	}

	var journalMode string
	if err := db.Raw("PRAGMA journal_mode;").Scan(&journalMode).Error; err != nil {
		t.Fatalf("query journal_mode failed: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("expected journal_mode=wal, got %q", journalMode)
	}

	var busyTimeout int
	if err := db.Raw("PRAGMA busy_timeout;").Scan(&busyTimeout).Error; err != nil {
		t.Fatalf("query busy_timeout failed: %v", err)
	}
	if busyTimeout != 5000 {
		t.Fatalf("expected busy_timeout=5000, got %d", busyTimeout)
	}

	var synchronous int
	if err := db.Raw("PRAGMA synchronous;").Scan(&synchronous).Error; err != nil {
		t.Fatalf("query synchronous failed: %v", err)
	}
	if synchronous != 1 {
		t.Fatalf("expected synchronous=1 (NORMAL), got %d", synchronous)
	}

	var tempStore int
	if err := db.Raw("PRAGMA temp_store;").Scan(&tempStore).Error; err != nil {
		t.Fatalf("query temp_store failed: %v", err)
	}
	if tempStore != 2 {
		t.Fatalf("expected temp_store=2 (MEMORY), got %d", tempStore)
	}

	var cacheSize int
	if err := db.Raw("PRAGMA cache_size;").Scan(&cacheSize).Error; err != nil {
		t.Fatalf("query cache_size failed: %v", err)
	}
	if cacheSize != -8000 {
		t.Fatalf("expected cache_size=-8000, got %d", cacheSize)
	}
}

func TestInitialPasswordFilePath(t *testing.T) {
	cases := []struct {
		name   string
		dbPath string
		want   string
	}{
		{name: "empty", dbPath: "", want: ""},
		{name: "blank", dbPath: "   ", want: ""},
		{name: "memory", dbPath: ":memory:", want: ""},
		{name: "file memory uri", dbPath: "file::memory:?cache=shared", want: ""},
		{name: "uppercase memory", dbPath: "FILE::MEMORY:", want: ""},
		{name: "normal file", dbPath: filepath.Join("data", "panel.db"), want: filepath.Join("data", "initial-password.txt")},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := InitialPasswordFilePath(tc.dbPath); got != tc.want {
				t.Fatalf("InitialPasswordFilePath(%q) = %q, want %q", tc.dbPath, got, tc.want)
			}
		})
	}
}

func TestInitSQLite_RandomInitialPasswordAndNoLogLeak(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "")

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	dbDir := filepath.Join(t.TempDir(), "nested-data")
	dbPath := filepath.Join(dbDir, "panel.db")
	db, err := InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	var admin domain.AdminUser
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("query admin failed: %v", err)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("admin123")); err == nil {
		t.Fatalf("default admin password must not be hardcoded admin123")
	}

	passFile := InitialPasswordFilePath(dbPath)
	if passFile == "" {
		t.Fatalf("expected non-empty InitialPasswordFilePath for %q", dbPath)
	}

	info, err := os.Stat(passFile)
	if err != nil {
		t.Fatalf("expected initial password file %q to exist: %v", passFile, err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("expected initial password file perm 0600, got %04o", perm)
		}
		dirInfo, err := os.Stat(dbDir)
		if err != nil {
			t.Fatalf("stat dbDir failed: %v", err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0700 {
			t.Fatalf("expected dbDir perm 0700, got %04o", perm)
		}
	}

	rawBytes, err := os.ReadFile(passFile)
	if err != nil {
		t.Fatalf("read initial password file failed: %v", err)
	}
	plainPass := strings.TrimSpace(string(rawBytes))
	if len(plainPass) != 20 {
		t.Fatalf("expected 20-char generated password, got len=%d", len(plainPass))
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(plainPass)); err != nil {
		t.Fatalf("stored admin hash does not match initial-password.txt: %v", err)
	}

	logs := logBuf.String()
	if strings.Contains(logs, plainPass) {
		t.Fatalf("slog output leaked plaintext initial password")
	}
	if !strings.Contains(logs, passFile) {
		t.Fatalf("expected slog output to contain password_file path %q, got: %s", passFile, logs)
	}
}

func TestInitSQLite_EnvInitialPasswordSkipsFile(t *testing.T) {
	const customPass = "Custom-Strong-Init-Pass-2026!"
	t.Setenv("PANEL_INIT_PASSWORD", "  "+customPass+"  ")

	var logBuf bytes.Buffer
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	db, err := InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	var admin domain.AdminUser
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("query admin failed: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(customPass)); err != nil {
		t.Fatalf("stored admin hash does not match PANEL_INIT_PASSWORD: %v", err)
	}

	passFile := InitialPasswordFilePath(dbPath)
	if _, err := os.Stat(passFile); !os.IsNotExist(err) {
		t.Fatalf("expected initial-password.txt NOT to exist when PANEL_INIT_PASSWORD is set, stat err=%v", err)
	}
	if strings.Contains(logBuf.String(), customPass) {
		t.Fatalf("slog output leaked PANEL_INIT_PASSWORD")
	}
}

func TestInitSQLite_ExistingDBUntouched(t *testing.T) {
	const firstPass = "First-Init-Password-2026!"
	t.Setenv("PANEL_INIT_PASSWORD", firstPass)

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	db1, err := InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("first InitSQLite failed: %v", err)
	}
	var admin1 domain.AdminUser
	if err := db1.Where("username = ?", "admin").First(&admin1).Error; err != nil {
		t.Fatalf("query initial admin failed: %v", err)
	}
	sqlDB1, err := db1.DB()
	if err != nil {
		t.Fatalf("db1.DB() failed: %v", err)
	}
	_ = sqlDB1.Close()

	// Re-open with PANEL_INIT_PASSWORD unset: must NOT overwrite admin or write initial-password.txt
	t.Setenv("PANEL_INIT_PASSWORD", "")
	db2, err := InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("second InitSQLite failed: %v", err)
	}
	sqlDB2, err := db2.DB()
	if err != nil {
		t.Fatalf("db2.DB() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB2.Close()
	})

	var admin2 domain.AdminUser
	if err := db2.Where("username = ?", "admin").First(&admin2).Error; err != nil {
		t.Fatalf("query reopened admin failed: %v", err)
	}
	if admin2.PasswordHash != admin1.PasswordHash {
		t.Fatalf("reopening existing DB modified admin password hash")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin2.PasswordHash), []byte(firstPass)); err != nil {
		t.Fatalf("reopened admin password hash no longer matches original password: %v", err)
	}

	passFile := InitialPasswordFilePath(dbPath)
	if _, err := os.Stat(passFile); !os.IsNotExist(err) {
		t.Fatalf("reopening existing DB must not create initial-password.txt, stat err=%v", err)
	}
}

func TestInitSQLite_MemoryDBSkipsPasswordFile(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "")

	db, err := InitSQLite(":memory:")
	if err != nil {
		t.Fatalf("InitSQLite(:memory:) failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
	})

	var admin domain.AdminUser
	if err := db.Where("username = ?", "admin").First(&admin).Error; err != nil {
		t.Fatalf("query admin failed: %v", err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte("admin123")); err == nil {
		t.Fatalf("memory DB default admin password must not be admin123")
	}
	if _, err := os.Stat("initial-password.txt"); !os.IsNotExist(err) {
		t.Fatalf("memory DB init must not write initial-password.txt to cwd")
	}
}

func TestInitSQLite_PropagatesBcryptError(t *testing.T) {
	// bcrypt rejects passwords longer than 72 bytes
	t.Setenv("PANEL_INIT_PASSWORD", strings.Repeat("A", 80))

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	db, err := InitSQLite(dbPath)
	if err == nil {
		if sqlDB, dbErr := db.DB(); dbErr == nil {
			_ = sqlDB.Close()
		}
		t.Fatalf("expected InitSQLite to propagate bcrypt error for >72-byte password, got nil")
	}
}
