package repository

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"panel/internal/domain"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestSQLiteBackupAdapter_FileDB_SnapshotAndVerify(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "Backup-Test-Pass-2026!")

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	pool, err := InitSQLitePool(dbPath)
	if err != nil {
		t.Fatalf("InitSQLitePool failed: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	ctx := context.Background()
	userRepo := NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	if err := userRepo.Create(ctx, &domain.User{
		UUID:     "11111111-1111-4111-8111-111111111111",
		Email:    "backup-user@example.com",
		SubToken: "backup-sub-token-1",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("seed user failed: %v", err)
	}
	settingRepo := NewSettingRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	if err := settingRepo.Set(ctx, "site_name", "BackupTestPanel"); err != nil {
		t.Fatalf("seed setting failed: %v", err)
	}
	auditRepo := NewGormAuditLogRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	if err := auditRepo.Create(ctx, &domain.AuditLog{
		Operator: "admin",
		IP:       "127.0.0.1",
		Action:   domain.ActionSettingUpdate,
		Target:   "settings",
		Details:  "seed",
		Status:   "SUCCESS",
	}); err != nil {
		t.Fatalf("seed audit log failed: %v", err)
	}

	adapter := NewSQLiteBackupAdapter(pool.WriteDB, dbPath)
	if adapter.IsMemory() {
		t.Fatalf("expected file DB IsMemory=false")
	}
	if adapter.DBFileSize() <= 0 {
		t.Fatalf("expected DBFileSize > 0, got %d", adapter.DBFileSize())
	}

	// 1. Export gzipped snapshot and verify
	var gzBytes []byte
	var gzSize int64
	err = adapter.WithSnapshot(ctx, true, func(r io.Reader, size int64) error {
		gzSize = size
		var readErr error
		gzBytes, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		t.Fatalf("WithSnapshot(gzip=true) failed: %v", err)
	}
	if gzSize != int64(len(gzBytes)) || len(gzBytes) < 2 || gzBytes[0] != 0x1f || gzBytes[1] != 0x8b {
		t.Fatalf("expected valid gzip snapshot bytes, size=%d len=%d", gzSize, len(gzBytes))
	}

	resGz, err := adapter.VerifyBackup(ctx, bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("VerifyBackup(gz) failed: %v", err)
	}
	if !resGz.Valid || !resGz.Compressed || resGz.IntegrityCheck != "ok" {
		t.Fatalf("unexpected gz verify result: %+v", resGz)
	}
	if resGz.MissingTables == nil || len(resGz.MissingTables) != 0 {
		t.Fatalf("expected non-nil empty missingTables, got %#v", resGz.MissingTables)
	}
	if resGz.RestoreSteps == nil || len(resGz.RestoreSteps) == 0 {
		t.Fatalf("expected non-empty restoreSteps, got %#v", resGz.RestoreSteps)
	}
	if resGz.Tables.Users != 1 || resGz.Tables.Settings != 1 || resGz.Tables.AdminUsers != 1 || resGz.Tables.AuditLogs != 1 {
		t.Fatalf("unexpected table counts: %+v", resGz.Tables)
	}

	// Ensure JSON marshaling produces [] for empty missingTables, never null
	rawJSON, err := json.Marshal(resGz)
	if err != nil {
		t.Fatalf("marshal verify result failed: %v", err)
	}
	if !strings.Contains(string(rawJSON), `"missingTables":[]`) {
		t.Fatalf("expected missingTables to marshal as [], got: %s", string(rawJSON))
	}

	// 2. Export uncompressed snapshot and verify
	var rawDBBytes []byte
	err = adapter.WithSnapshot(ctx, false, func(r io.Reader, size int64) error {
		var readErr error
		rawDBBytes, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		t.Fatalf("WithSnapshot(gzip=false) failed: %v", err)
	}
	if !bytes.HasPrefix(rawDBBytes, []byte(sqliteMagicHeader)) {
		t.Fatalf("expected raw snapshot to start with SQLite magic header")
	}

	resRaw, err := adapter.VerifyBackup(ctx, bytes.NewReader(rawDBBytes))
	if err != nil {
		t.Fatalf("VerifyBackup(raw) failed: %v", err)
	}
	if !resRaw.Valid || resRaw.Compressed || resRaw.IntegrityCheck != "ok" {
		t.Fatalf("unexpected raw verify result: %+v", resRaw)
	}
	if resRaw.RawSizeBytes != int64(len(rawDBBytes)) {
		t.Fatalf("expected rawSizeBytes=%d, got %d", len(rawDBBytes), resRaw.RawSizeBytes)
	}
}

func TestSQLiteBackupAdapter_MemoryDB_SnapshotAndVerify(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "Memory-Backup-Pass-2026!")

	pool, err := InitSQLitePool(":memory:")
	if err != nil {
		t.Fatalf("InitSQLitePool(:memory:) failed: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	ctx := context.Background()
	userRepo := NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	if err := userRepo.Create(ctx, &domain.User{
		UUID:     "22222222-2222-4222-8222-222222222222",
		Email:    "mem-backup@example.com",
		SubToken: "mem-backup-tok",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("seed memory user failed: %v", err)
	}

	adapter := NewSQLiteBackupAdapter(pool.WriteDB, ":memory:")
	if !adapter.IsMemory() {
		t.Fatalf("expected memory DB IsMemory=true")
	}
	if adapter.DBFileSize() != 0 {
		t.Fatalf("expected memory DB DBFileSize=0, got %d", adapter.DBFileSize())
	}

	var gzBytes []byte
	err = adapter.WithSnapshot(ctx, true, func(r io.Reader, size int64) error {
		var readErr error
		gzBytes, readErr = io.ReadAll(r)
		return readErr
	})
	if err != nil {
		t.Fatalf("WithSnapshot on :memory: failed: %v", err)
	}

	res, err := adapter.VerifyBackup(ctx, bytes.NewReader(gzBytes))
	if err != nil {
		t.Fatalf("VerifyBackup on :memory: snapshot failed: %v", err)
	}
	if !res.Valid || res.Tables.Users != 1 || res.Tables.AdminUsers != 1 {
		t.Fatalf("unexpected memory snapshot verify result: %+v", res)
	}
}

func TestSQLiteBackupAdapter_VerifyRejectsInvalidCorruptAndGzipBomb(t *testing.T) {
	adapter := NewSQLiteBackupAdapter(nil, "data/panel.db")
	ctx := context.Background()

	t.Run("empty input", func(t *testing.T) {
		_, err := adapter.VerifyBackup(ctx, bytes.NewReader(nil))
		if !errors.Is(err, domain.ErrBackupInvalid) {
			t.Fatalf("expected ErrBackupInvalid, got %v", err)
		}
	})

	t.Run("non-sqlite text", func(t *testing.T) {
		_, err := adapter.VerifyBackup(ctx, strings.NewReader("this is definitely not a sqlite database file"))
		if !errors.Is(err, domain.ErrBackupInvalid) {
			t.Fatalf("expected ErrBackupInvalid, got %v", err)
		}
	})

	t.Run("corrupt gzip stream", func(t *testing.T) {
		badGz := []byte{0x1f, 0x8b, 0x08, 0x00, 0xde, 0xad, 0xbe, 0xef}
		_, err := adapter.VerifyBackup(ctx, bytes.NewReader(badGz))
		if !errors.Is(err, domain.ErrBackupInvalid) {
			t.Fatalf("expected ErrBackupInvalid, got %v", err)
		}
	})

	t.Run("fake sqlite header with corrupt body", func(t *testing.T) {
		fake := append([]byte(sqliteMagicHeader), bytes.Repeat([]byte{0xff}, 4096)...)
		_, err := adapter.VerifyBackup(ctx, bytes.NewReader(fake))
		if !errors.Is(err, domain.ErrBackupInvalid) {
			t.Fatalf("expected ErrBackupInvalid for corrupt sqlite body, got %v", err)
		}
	})

	t.Run("gzip bomb exceeds 64MB decompression cap", func(t *testing.T) {
		var buf bytes.Buffer
		gzw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		if err != nil {
			t.Fatalf("gzip.NewWriterLevel failed: %v", err)
		}
		chunk := make([]byte, 1024*1024) // 1MB zeros compresses to ~1KB
		for i := 0; i < 66; i++ {
			if _, err := gzw.Write(chunk); err != nil {
				t.Fatalf("write gzip bomb failed: %v", err)
			}
		}
		if err := gzw.Close(); err != nil {
			t.Fatalf("close gzip bomb failed: %v", err)
		}

		_, err = adapter.VerifyBackup(ctx, bytes.NewReader(buf.Bytes()))
		if !errors.Is(err, domain.ErrBackupTooLarge) {
			t.Fatalf("expected ErrBackupTooLarge for 66MB gzip bomb, got %v", err)
		}
	})
}

func TestSQLiteBackupAdapter_VerifyMissingAndOptionalTables(t *testing.T) {
	ctx := context.Background()

	t.Run("missing required tables returns valid=false with missingTables list", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "partial.db")
		db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		if err != nil {
			t.Fatalf("open partial db failed: %v", err)
		}
		if err := db.Exec("CREATE TABLE users (id INTEGER PRIMARY KEY); INSERT INTO users VALUES (1);").Error; err != nil {
			t.Fatalf("create users table failed: %v", err)
		}
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()

		adapter := NewSQLiteBackupAdapter(nil, "data/panel.db")
		raw, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("read partial db failed: %v", err)
		}

		res, err := adapter.VerifyBackup(ctx, bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("VerifyBackup failed: %v", err)
		}
		if res.Valid {
			t.Fatalf("expected Valid=false when required tables are missing, got %+v", res)
		}
		if res.IntegrityCheck != "ok" {
			t.Fatalf("expected IntegrityCheck='ok', got %q", res.IntegrityCheck)
		}
		if len(res.MissingTables) != 4 {
			t.Fatalf("expected 4 missing tables, got %v", res.MissingTables)
		}
		if res.Tables.Users != 1 || res.Tables.AuditLogs != 0 {
			t.Fatalf("unexpected counts: %+v", res.Tables)
		}
	})

	t.Run("optional audit_logs absent still passes valid=true", func(t *testing.T) {
		dbPath := filepath.Join(t.TempDir(), "no-audit.db")
		db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		if err != nil {
			t.Fatalf("open no-audit db failed: %v", err)
		}
		for _, tbl := range requiredBackupTables {
			if err := db.Exec("CREATE TABLE " + tbl + " (id INTEGER PRIMARY KEY)").Error; err != nil {
				t.Fatalf("create table %s failed: %v", tbl, err)
			}
		}
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()

		adapter := NewSQLiteBackupAdapter(nil, "data/panel.db")
		raw, err := os.ReadFile(dbPath)
		if err != nil {
			t.Fatalf("read no-audit db failed: %v", err)
		}

		res, err := adapter.VerifyBackup(ctx, bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("VerifyBackup failed: %v", err)
		}
		if !res.Valid || len(res.MissingTables) != 0 || res.Tables.AuditLogs != 0 {
			t.Fatalf("expected Valid=true with 0 audit_logs, got %+v", res)
		}
	})
}


