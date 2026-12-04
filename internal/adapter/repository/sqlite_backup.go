package repository

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"panel/internal/domain"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	backupMaxDecompressedBytes = 64 * 1024 * 1024 // 64MB decompression cap against gzip bombs
	sqliteMagicHeader          = "SQLite format 3\x00"
)

var requiredBackupTables = []string{
	"users",
	"inbounds",
	"nodes",
	"settings",
	"admin_users",
}

var _ domain.SQLiteBackuper = (*SQLiteBackupAdapter)(nil)

// SQLiteBackupAdapter performs consistent VACUUM INTO hot snapshots and read-only backup verification.
type SQLiteBackupAdapter struct {
	writeDB *gorm.DB
	dbPath  string
}

// NewSQLiteBackupAdapter creates a SQLiteBackupAdapter bound to the panel WriteDB and configured path.
func NewSQLiteBackupAdapter(writeDB *gorm.DB, dbPath string) *SQLiteBackupAdapter {
	if strings.TrimSpace(dbPath) == "" {
		dbPath = "data/panel.db"
	}
	return &SQLiteBackupAdapter{
		writeDB: writeDB,
		dbPath:  dbPath,
	}
}

func (a *SQLiteBackupAdapter) DBPath() string {
	return a.dbPath
}

func (a *SQLiteBackupAdapter) IsMemory() bool {
	return isMemorySQLitePath(a.dbPath)
}

func (a *SQLiteBackupAdapter) DBFileSize() int64 {
	if a.IsMemory() {
		return 0
	}
	cleanPath := domain.CleanSQLiteFilePath(a.dbPath)
	var total int64
	if info, err := os.Stat(cleanPath); err == nil && !info.IsDir() {
		total += info.Size()
	}
	if walInfo, err := os.Stat(cleanPath + "-wal"); err == nil && !walInfo.IsDir() {
		total += walInfo.Size()
	}
	return total
}

// WithSnapshot creates a consistent SQLite snapshot using VACUUM INTO inside a 0700 temp dir,
// optionally gzips it (0600 perms), streams it to consume, and always cleans up the temp dir.
func (a *SQLiteBackupAdapter) WithSnapshot(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error {
	if a == nil || a.writeDB == nil {
		return errors.New("sqlite write db is not initialized")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	tmpDir, err := os.MkdirTemp("", "xray-panel-backup-*")
	if err != nil {
		return fmt.Errorf("create backup temp dir failed: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := os.Chmod(tmpDir, 0700); err != nil {
		return fmt.Errorf("chmod backup temp dir failed: %w", err)
	}

	snapshotPath := filepath.Join(tmpDir, "snapshot.db")
	if err := a.writeDB.WithContext(ctx).Exec("VACUUM INTO ?", snapshotPath).Error; err != nil {
		return fmt.Errorf("sqlite vacuum into failed: %w", err)
	}
	if err := os.Chmod(snapshotPath, 0600); err != nil {
		return fmt.Errorf("chmod snapshot file failed: %w", err)
	}

	finalPath := snapshotPath
	if compressGzip {
		gzPath := filepath.Join(tmpDir, "snapshot.db.gz")
		if err := compressFileGzip(snapshotPath, gzPath); err != nil {
			return err
		}
		finalPath = gzPath
	}

	info, err := os.Stat(finalPath)
	if err != nil {
		return fmt.Errorf("stat backup artifact failed: %w", err)
	}

	f, err := os.Open(finalPath)
	if err != nil {
		return fmt.Errorf("open backup artifact failed: %w", err)
	}
	defer f.Close() // LIFO: closes before os.RemoveAll(tmpDir)

	return consume(f, info.Size())
}

func compressFileGzip(srcPath, dstPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("open snapshot for gzip failed: %w", err)
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("create gzip backup file failed: %w", err)
	}

	gzw := gzip.NewWriter(dst)
	if _, err := io.Copy(gzw, src); err != nil {
		_ = gzw.Close()
		_ = dst.Close()
		return fmt.Errorf("compress snapshot failed: %w", err)
	}
	if err := gzw.Close(); err != nil {
		_ = dst.Close()
		return fmt.Errorf("finalize gzip stream failed: %w", err)
	}
	if err := dst.Close(); err != nil {
		return fmt.Errorf("close gzip backup file failed: %w", err)
	}
	if err := os.Chmod(dstPath, 0600); err != nil {
		return fmt.Errorf("chmod gzip backup file failed: %w", err)
	}
	return nil
}

// VerifyBackup inspects a .db or .db.gz stream in read-only mode with a strict 64MB decompression cap.
func (a *SQLiteBackupAdapter) VerifyBackup(ctx context.Context, r io.Reader) (*domain.BackupVerifyResult, error) {
	if r == nil {
		return nil, fmt.Errorf("%w: empty backup reader", domain.ErrBackupInvalid)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	br := bufio.NewReader(r)
	magic, err := br.Peek(2)
	if err != nil {
		return nil, fmt.Errorf("%w: file is empty or too small", domain.ErrBackupInvalid)
	}

	compressed := magic[0] == 0x1f && magic[1] == 0x8b
	var dataReader io.Reader = br
	if compressed {
		gzr, gzErr := gzip.NewReader(br)
		if gzErr != nil {
			return nil, fmt.Errorf("%w: invalid gzip archive: %v", domain.ErrBackupInvalid, gzErr)
		}
		defer gzr.Close()
		dataReader = gzr
	}

	tmpDir, err := os.MkdirTemp("", "xray-panel-verify-*")
	if err != nil {
		return nil, fmt.Errorf("create verify temp dir failed: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	if err := os.Chmod(tmpDir, 0700); err != nil {
		return nil, fmt.Errorf("chmod verify temp dir failed: %w", err)
	}

	verifyPath := filepath.Join(tmpDir, "verify.db")
	outFile, err := os.OpenFile(verifyPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return nil, fmt.Errorf("create temp verify file failed: %w", err)
	}

	limited := io.LimitReader(dataReader, backupMaxDecompressedBytes+1)
	written, copyErr := io.Copy(outFile, limited)
	closeErr := outFile.Close()
	if copyErr != nil {
		return nil, fmt.Errorf("%w: failed to read backup data: %v", domain.ErrBackupInvalid, copyErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close temp verify file failed: %w", closeErr)
	}
	if written > backupMaxDecompressedBytes {
		return nil, fmt.Errorf("%w: decompressed backup exceeds 64MB limit", domain.ErrBackupTooLarge)
	}
	if written < int64(len(sqliteMagicHeader)) {
		return nil, fmt.Errorf("%w: file is smaller than SQLite header", domain.ErrBackupInvalid)
	}

	if err := os.Chmod(verifyPath, 0600); err != nil {
		return nil, fmt.Errorf("chmod verify file failed: %w", err)
	}

	// Verify 16-byte SQLite 3 magic header before opening with SQLite driver.
	hdrFile, err := os.Open(verifyPath)
	if err != nil {
		return nil, fmt.Errorf("reopen temp verify file failed: %w", err)
	}
	hdr := make([]byte, len(sqliteMagicHeader))
	_, hdrErr := io.ReadFull(hdrFile, hdr)
	_ = hdrFile.Close()
	if hdrErr != nil || string(hdr) != sqliteMagicHeader {
		return nil, fmt.Errorf("%w: file does not have a valid SQLite 3 header", domain.ErrBackupInvalid)
	}

	dsn := fmt.Sprintf("%s?mode=ro&_pragma=query_only(1)&_pragma=busy_timeout(2000)&_pragma=temp_store(MEMORY)", verifyPath)
	inspectDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("%w: failed to open sqlite backup: %v", domain.ErrBackupInvalid, err)
	}
	sqlDB, err := inspectDB.DB()
	if err != nil {
		return nil, fmt.Errorf("%w: failed to get underlying sql.DB: %v", domain.ErrBackupInvalid, err)
	}
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close() // LIFO: closes before os.RemoveAll(tmpDir)

	var integrity string
	if err := inspectDB.WithContext(ctx).Raw("PRAGMA integrity_check(1)").Scan(&integrity).Error; err != nil {
		return nil, fmt.Errorf("%w: integrity check failed: %v", domain.ErrBackupInvalid, err)
	}
	integrity = strings.TrimSpace(integrity)

	var tableNames []string
	if err := inspectDB.WithContext(ctx).
		Raw("SELECT name FROM sqlite_master WHERE type = 'table'").
		Scan(&tableNames).Error; err != nil {
		return nil, fmt.Errorf("%w: failed to query sqlite schema: %v", domain.ErrBackupInvalid, err)
	}

	tableSet := make(map[string]struct{}, len(tableNames))
	for _, name := range tableNames {
		tableSet[name] = struct{}{}
	}

	missingTables := make([]string, 0)
	for _, req := range requiredBackupTables {
		if _, ok := tableSet[req]; !ok {
			missingTables = append(missingTables, req)
		}
	}

	countTable := func(table string) (int64, error) {
		if _, ok := tableSet[table]; !ok {
			return 0, nil
		}
		var query string
		switch table {
		case "users":
			query = "SELECT COUNT(*) FROM users"
		case "inbounds":
			query = "SELECT COUNT(*) FROM inbounds"
		case "nodes":
			query = "SELECT COUNT(*) FROM nodes"
		case "settings":
			query = "SELECT COUNT(*) FROM settings"
		case "admin_users":
			query = "SELECT COUNT(*) FROM admin_users"
		case "audit_logs":
			query = "SELECT COUNT(*) FROM audit_logs"
		default:
			return 0, nil
		}
		var cnt int64
		if err := inspectDB.WithContext(ctx).Raw(query).Scan(&cnt).Error; err != nil {
			return 0, err
		}
		return cnt, nil
	}

	var counts domain.BackupTableCounts
	var countErr error
	if counts.Users, countErr = countTable("users"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count users: %v", domain.ErrBackupInvalid, countErr)
	}
	if counts.Inbounds, countErr = countTable("inbounds"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count inbounds: %v", domain.ErrBackupInvalid, countErr)
	}
	if counts.Nodes, countErr = countTable("nodes"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count nodes: %v", domain.ErrBackupInvalid, countErr)
	}
	if counts.Settings, countErr = countTable("settings"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count settings: %v", domain.ErrBackupInvalid, countErr)
	}
	if counts.AdminUsers, countErr = countTable("admin_users"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count admin_users: %v", domain.ErrBackupInvalid, countErr)
	}
	if counts.AuditLogs, countErr = countTable("audit_logs"); countErr != nil {
		return nil, fmt.Errorf("%w: failed to count audit_logs: %v", domain.ErrBackupInvalid, countErr)
	}

	valid := strings.EqualFold(integrity, "ok") && len(missingTables) == 0

	return &domain.BackupVerifyResult{
		Valid:          valid,
		Compressed:     compressed,
		RawSizeBytes:   written,
		IntegrityCheck: integrity,
		MissingTables:  missingTables,
		Tables:         counts,
		RestoreSteps:   domain.BuildRestoreSteps(a.dbPath, compressed),
	}, nil
}
