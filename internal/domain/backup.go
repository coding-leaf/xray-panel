package domain

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

var (
	ErrBackupInProgress      = errors.New("database backup is already in progress")
	ErrBackupInvalid         = errors.New("invalid database backup file")
	ErrBackupTooLarge        = errors.New("backup file exceeds maximum allowed size")
	ErrTelegramNotConfigured = errors.New("telegram bot token or admin chat id is not configured")
)

const (
	SettingBackupTGEnabled       = "backup_tg_enabled"
	SettingBackupTGIntervalHours = "backup_tg_interval_hours"
	SettingBackupLastSentAt      = "backup_last_sent_at"
	SettingBackupLastError       = "backup_last_error"
	SettingBackupLastSize        = "backup_last_size"

	BackupMinIntervalHours     = 1
	BackupMaxIntervalHours     = 720
	BackupDefaultIntervalHours = 24

	ActionBackupDownload = "BACKUP_DOWNLOAD"
	ActionBackupTelegram = "BACKUP_TELEGRAM"
	ActionBackupVerify   = "BACKUP_VERIFY"
)

// BackupStatus represents the current database backup configuration, runtime state, and restore guidance.
type BackupStatus struct {
	DBPath             string `json:"dbPath"`
	DBSizeBytes        int64  `json:"dbSizeBytes"`
	IsMemory           bool   `json:"isMemory"`
	TelegramConfigured bool   `json:"telegramConfigured"`
	ScheduleEnabled    bool   `json:"scheduleEnabled"`
	IntervalHours      int    `json:"intervalHours"`
	LastSentAt         string `json:"lastSentAt"`
	LastError          string `json:"lastError"`
	LastSizeBytes      int64  `json:"lastSizeBytes"`
	RestoreCommand     string `json:"restoreCommand"`
}

// BackupTelegramResult represents the result of sending a hot backup snapshot to Telegram.
type BackupTelegramResult struct {
	Message   string `json:"message"`
	FileName  string `json:"fileName"`
	SizeBytes int64  `json:"sizeBytes"`
	SentAt    string `json:"sentAt"`
}

// BackupTableCounts holds row counts of core panel tables found in a verified backup snapshot.
type BackupTableCounts struct {
	Users      int64 `json:"users"`
	Inbounds   int64 `json:"inbounds"`
	Nodes      int64 `json:"nodes"`
	Settings   int64 `json:"settings"`
	AdminUsers int64 `json:"adminUsers"`
	AuditLogs  int64 `json:"auditLogs"`
}

// BackupVerifyResult represents the read-only verification report for an uploaded backup file.
type BackupVerifyResult struct {
	Valid          bool              `json:"valid"`
	Compressed     bool              `json:"compressed"`
	RawSizeBytes   int64             `json:"rawSizeBytes"`
	IntegrityCheck string            `json:"integrityCheck"`
	MissingTables  []string          `json:"missingTables"`
	Tables         BackupTableCounts `json:"tables"`
	RestoreSteps   []string          `json:"restoreSteps"`
}

// SQLiteBackuper abstracts SQLite VACUUM INTO snapshot export and read-only verification.
type SQLiteBackuper interface {
	DBPath() string
	IsMemory() bool
	DBFileSize() int64
	WithSnapshot(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error
	VerifyBackup(ctx context.Context, r io.Reader) (*BackupVerifyResult, error)
}

// CleanSQLiteFilePath strips URI query parameters and returns a display-safe path for restore instructions.
func CleanSQLiteFilePath(dbPath string) string {
	trimmed := strings.TrimSpace(dbPath)
	if trimmed == "" {
		return "data/panel.db"
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, ":memory:") || strings.Contains(lower, "mode=memory") {
		return "data/panel.db"
	}
	if idx := strings.IndexByte(trimmed, '?'); idx >= 0 {
		trimmed = trimmed[:idx]
	}
	trimmed = strings.TrimPrefix(trimmed, "file:")
	if trimmed == "" {
		return "data/panel.db"
	}
	return trimmed
}

// BuildRestoreCommand generates a safe offline restore command for the configured database path.
func BuildRestoreCommand(dbPath string) string {
	cleanPath := CleanSQLiteFilePath(dbPath)
	return fmt.Sprintf(
		"systemctl stop xray-panel && cp %q \"%s.bak.$(date +%%Y%%m%%d%%H%%M%%S)\" && rm -f \"%s-wal\" \"%s-shm\" && gzip -dc xray-panel-backup.db.gz > %q && chmod 600 %q && systemctl start xray-panel",
		cleanPath, cleanPath, cleanPath, cleanPath, cleanPath, cleanPath,
	)
}

// BuildRestoreSteps generates ordered offline restore steps (always returning a non-nil slice).
func BuildRestoreSteps(dbPath string, compressed bool) []string {
	cleanPath := CleanSQLiteFilePath(dbPath)
	steps := make([]string, 0, 5)
	steps = append(steps, "停止面板服务：systemctl stop xray-panel（Docker 部署请执行 docker compose stop）")
	steps = append(steps, fmt.Sprintf("备份现役数据库并清理旧 WAL/SHM：cp %q \"%s.bak\" && rm -f \"%s-wal\" \"%s-shm\"", cleanPath, cleanPath, cleanPath, cleanPath))
	if compressed {
		steps = append(steps, fmt.Sprintf("解压热备文件覆盖目标库：gzip -dc xray-panel-backup.db.gz > %q", cleanPath))
	} else {
		steps = append(steps, fmt.Sprintf("复制热备文件覆盖目标库：cp xray-panel-backup.db %q", cleanPath))
	}
	steps = append(steps, fmt.Sprintf("收紧数据库文件权限为仅属主可读写：chmod 600 %q", cleanPath))
	steps = append(steps, "重新启动面板服务并登录校验用户与节点数据：systemctl start xray-panel")
	return steps
}
