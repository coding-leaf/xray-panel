package repository

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"panel/internal/domain"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	initialPasswordLength   = 20
	initialPasswordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
)

func isMemorySQLitePath(dbPath string) bool {
	lower := strings.ToLower(strings.TrimSpace(dbPath))
	return strings.Contains(lower, ":memory:") || strings.Contains(lower, "mode=memory")
}

// InitialPasswordFilePath returns the path to the one-time initial password file
// adjacent to the SQLite database, or "" for empty / in-memory SQLite DSNs.
func InitialPasswordFilePath(dbPath string) string {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" || isMemorySQLitePath(trimmed) {
		return ""
	}
	return filepath.Join(filepath.Dir(trimmed), "initial-password.txt")
}

func generateInitialPassword(r io.Reader, length int) (string, error) {
	const alphabetLen = len(initialPasswordAlphabet)
	const maxByte = byte(256 - (256 % alphabetLen))

	out := make([]byte, 0, length)
	buf := make([]byte, length*2)
	for len(out) < length {
		if _, err := io.ReadFull(r, buf); err != nil {
			return "", fmt.Errorf("read random bytes for initial password failed: %w", err)
		}
		for _, b := range buf {
			if b >= maxByte {
				continue
			}
			out = append(out, initialPasswordAlphabet[int(b)%alphabetLen])
			if len(out) == length {
				break
			}
		}
	}
	return string(out), nil
}

func writeInitialPasswordFile(path, password string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return fmt.Errorf("open initial password file failed: %w", err)
	}
	if _, err := f.WriteString(password + "\n"); err != nil {
		_ = f.Close()
		return fmt.Errorf("write initial password file failed: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close initial password file failed: %w", err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		return fmt.Errorf("chmod initial password file failed: %w", err)
	}
	return nil
}

func InitSQLite(dbPath string) (*gorm.DB, error) {
	if dbPath == "" {
		dbPath = "data/panel.db"
	}

	if !isMemorySQLitePath(dbPath) {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return nil, fmt.Errorf("create db dir failed: %w", err)
			}
		}
	}

	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	dsn := fmt.Sprintf("%s%s_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)", dbPath, sep)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite db failed: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying sql.DB failed: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	// 自动迁移数据表
	err = db.AutoMigrate(
		&domain.User{},
		&domain.Inbound{},
		&domain.Node{},
		&domain.NodeTrafficBatch{},
		&domain.NodeTrafficDaily{},
		&domain.TrafficLog{},
		&domain.ConfigSnapshot{},
		&domain.Setting{},
		&domain.AdminUser{},
		&domain.Ticket{},
		&domain.AuditLog{},
	)
	if err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("db automigrate failed: %w", err)
	}

	// 初始化默认管理员（优先使用 PANEL_INIT_PASSWORD，未设置则生成高熵随机密码并写入 0600 文件）
	var count int64
	if err := db.Model(&domain.AdminUser{}).Count(&count).Error; err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("count admin users failed: %w", err)
	}
	if count == 0 {
		initPass := strings.TrimSpace(os.Getenv("PANEL_INIT_PASSWORD"))
		generated := false
		if initPass == "" {
			initPass, err = generateInitialPassword(rand.Reader, initialPasswordLength)
			if err != nil {
				_ = sqlDB.Close()
				return nil, err
			}
			generated = true
		}

		hash, err := bcrypt.GenerateFromPassword([]byte(initPass), bcrypt.DefaultCost)
		if err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("hash default admin password failed: %w", err)
		}

		now := time.Now()
		defaultAdmin := &domain.AdminUser{
			Username:     "admin",
			PasswordHash: string(hash),
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		passFile := ""
		if generated {
			passFile = InitialPasswordFilePath(dbPath)
		}

		if err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(defaultAdmin).Error; err != nil {
				return fmt.Errorf("create default admin failed: %w", err)
			}
			if generated && passFile != "" {
				if err := writeInitialPasswordFile(passFile, initPass); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			_ = sqlDB.Close()
			return nil, err
		}

		if generated && passFile != "" {
			slog.Warn(
				"Initialized default admin with generated random password; read file and change password immediately",
				slog.String("username", "admin"),
				slog.String("password_file", passFile),
			)
		} else if !generated {
			slog.Info("Initialized default admin from PANEL_INIT_PASSWORD", slog.String("username", "admin"))
		}
	}

	return db, nil
}

const sqliteReadPoolMaxConns = 4

// SQLitePool encapsulates separate write (MaxOpenConns=1) and read-only WAL pools.
// For in-memory SQLite DSNs, ReadDB aliases WriteDB to preserve single-instance visibility.
type SQLitePool struct {
	WriteDB *gorm.DB
	ReadDB  *gorm.DB
}

// Close releases both read and write SQLite pools safely (handling aliased in-memory pools).
func (p *SQLitePool) Close() error {
	if p == nil {
		return nil
	}
	var errs []error
	var writeSQLDB interface{ Close() error }
	if p.WriteDB != nil {
		if raw, err := p.WriteDB.DB(); err == nil {
			writeSQLDB = raw
		} else {
			errs = append(errs, err)
		}
	}
	if p.ReadDB != nil && p.ReadDB != p.WriteDB {
		if raw, err := p.ReadDB.DB(); err == nil {
			if raw != writeSQLDB {
				if cErr := raw.Close(); cErr != nil {
					errs = append(errs, cErr)
				}
			}
		} else {
			errs = append(errs, err)
		}
	}
	if writeSQLDB != nil {
		if cErr := writeSQLDB.Close(); cErr != nil {
			errs = append(errs, cErr)
		}
	}
	return errors.Join(errs...)
}

// OpenSQLiteReadOnly opens a concurrent read-only pool for file-backed SQLite databases,
// or returns writeDB directly when dbPath targets an in-memory database.
func OpenSQLiteReadOnly(dbPath string, writeDB *gorm.DB) (*gorm.DB, error) {
	if dbPath == "" {
		dbPath = "data/panel.db"
	}
	if isMemorySQLitePath(dbPath) {
		return writeDB, nil
	}

	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	dsn := fmt.Sprintf("%s%smode=ro&_pragma=query_only(1)&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)&_pragma=cache_size(-8000)", dbPath, sep)
	readDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite read-only pool failed: %w", err)
	}

	sqlDB, err := readDB.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying read sql.DB failed: %w", err)
	}
	sqlDB.SetMaxOpenConns(sqliteReadPoolMaxConns)
	sqlDB.SetMaxIdleConns(sqliteReadPoolMaxConns)
	return readDB, nil
}

// InitSQLitePool initializes the write pool via InitSQLite and opens the concurrent read-only pool.
func InitSQLitePool(dbPath string) (*SQLitePool, error) {
	if dbPath == "" {
		dbPath = "data/panel.db"
	}
	writeDB, err := InitSQLite(dbPath)
	if err != nil {
		return nil, err
	}
	readDB, err := OpenSQLiteReadOnly(dbPath, writeDB)
	if err != nil {
		if raw, rawErr := writeDB.DB(); rawErr == nil {
			_ = raw.Close()
		}
		return nil, err
	}
	return &SQLitePool{
		WriteDB: writeDB,
		ReadDB:  readDB,
	}, nil
}
