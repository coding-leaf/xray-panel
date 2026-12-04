package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"panel/internal/domain"
)

const telegramBackupMaxBytes = 50 * 1024 * 1024

// BackupDocumentSender abstracts the minimal Telegram capability required by BackupService.
type BackupDocumentSender interface {
	IsConfigured() bool
	SendDocument(ctx context.Context, fileName string, data []byte, caption string) error
}

// BackupService orchestrates SQLite hot snapshots, Telegram delivery, verification, and audit logging.
type BackupService struct {
	backuper    domain.SQLiteBackuper
	settingRepo domain.SettingRepository
	botSender   BackupDocumentSender
	auditSvc    *AuditLogService
	mu          sync.Mutex
	nowFunc     func() time.Time
}

func NewBackupService(
	backuper domain.SQLiteBackuper,
	settingRepo domain.SettingRepository,
	botSender BackupDocumentSender,
	auditSvc *AuditLogService,
) *BackupService {
	return &BackupService{
		backuper:    backuper,
		settingRepo: settingRepo,
		botSender:   botSender,
		auditSvc:    auditSvc,
		nowFunc:     time.Now,
	}
}

// WithNowFunc overrides the clock for deterministic unit testing.
func (s *BackupService) WithNowFunc(fn func() time.Time) *BackupService {
	if fn != nil {
		s.nowFunc = fn
	}
	return s
}

func (s *BackupService) now() time.Time {
	if s.nowFunc != nil {
		return s.nowFunc()
	}
	return time.Now()
}

func parseBackupIntervalHours(raw string) int {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < domain.BackupMinIntervalHours || n > domain.BackupMaxIntervalHours {
		return domain.BackupDefaultIntervalHours
	}
	return n
}

func formatBackupBytes(size int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case size >= mb:
		return fmt.Sprintf("%.2f MB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.2f KB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

// GetStatus returns current database metadata, Telegram schedule config, last backup telemetry, and restore command.
func (s *BackupService) GetStatus(ctx context.Context) (*domain.BackupStatus, error) {
	if s.backuper == nil {
		return nil, errors.New("backup adapter is not initialized")
	}
	settings := make(map[string]string)
	if s.settingRepo != nil {
		loaded, err := s.settingRepo.GetAll(ctx)
		if err != nil {
			return nil, fmt.Errorf("load backup settings failed: %w", err)
		}
		settings = loaded
	}

	scheduleEnabled := strings.EqualFold(strings.TrimSpace(settings[domain.SettingBackupTGEnabled]), "true")
	intervalHours := parseBackupIntervalHours(settings[domain.SettingBackupTGIntervalHours])
	lastSentAt := strings.TrimSpace(settings[domain.SettingBackupLastSentAt])
	lastError := settings[domain.SettingBackupLastError]
	var lastSizeBytes int64
	if rawSize := strings.TrimSpace(settings[domain.SettingBackupLastSize]); rawSize != "" {
		if parsed, err := strconv.ParseInt(rawSize, 10, 64); err == nil && parsed >= 0 {
			lastSizeBytes = parsed
		}
	}

	return &domain.BackupStatus{
		DBPath:             s.backuper.DBPath(),
		DBSizeBytes:        s.backuper.DBFileSize(),
		IsMemory:           s.backuper.IsMemory(),
		TelegramConfigured: s.botSender != nil && s.botSender.IsConfigured(),
		ScheduleEnabled:    scheduleEnabled,
		IntervalHours:      intervalHours,
		LastSentAt:         lastSentAt,
		LastError:          lastError,
		LastSizeBytes:      lastSizeBytes,
		RestoreCommand:     domain.BuildRestoreCommand(s.backuper.DBPath()),
	}, nil
}

// DownloadSnapshot creates a hot SQLite snapshot (gz or raw db), streams it via writeStream, and records an audit log.
func (s *BackupService) DownloadSnapshot(
	ctx context.Context,
	format string,
	operator, clientIP string,
	writeStream func(fileName, contentType string, size int64, r io.Reader) error,
) error {
	if s.backuper == nil {
		return errors.New("backup adapter is not initialized")
	}

	normFmt := strings.ToLower(strings.TrimSpace(format))
	var (
		compress    bool
		ext         string
		contentType string
	)
	switch normFmt {
	case "", "gz":
		compress = true
		ext = ".db.gz"
		contentType = "application/gzip"
	case "db":
		compress = false
		ext = ".db"
		contentType = "application/octet-stream"
	default:
		return fmt.Errorf("%w: format must be \"gz\" or \"db\"", domain.ErrInvalidInput)
	}

	if !s.mu.TryLock() {
		return domain.ErrBackupInProgress
	}
	defer s.mu.Unlock()

	ts := s.now().UTC().Format("20060102-150405")
	fileName := fmt.Sprintf("xray-panel-backup-%s%s", ts, ext)

	var artifactSize int64
	err := s.backuper.WithSnapshot(ctx, compress, func(r io.Reader, size int64) error {
		artifactSize = size
		if writeStream == nil {
			return nil
		}
		return writeStream(fileName, contentType, size, r)
	})

	if err != nil {
		s.recordAudit(ctx, operator, clientIP, domain.ActionBackupDownload, fileName,
			fmt.Sprintf("下载 SQLite 热备失败 (%s): %v", format, err), "FAILED")
		return err
	}

	s.recordAudit(ctx, operator, clientIP, domain.ActionBackupDownload, fileName,
		fmt.Sprintf("下载 SQLite 热备成功 (%s, %s)", fileName, formatBackupBytes(artifactSize)), "SUCCESS")
	return nil
}

// SendToTelegram creates a gzipped SQLite hot snapshot and sends it to the configured Telegram admin chat.
func (s *BackupService) SendToTelegram(ctx context.Context, operator, clientIP string) (*domain.BackupTelegramResult, error) {
	if s.backuper == nil {
		return nil, errors.New("backup adapter is not initialized")
	}
	if s.botSender == nil || !s.botSender.IsConfigured() {
		return nil, domain.ErrTelegramNotConfigured
	}

	if !s.mu.TryLock() {
		return nil, domain.ErrBackupInProgress
	}
	defer s.mu.Unlock()

	now := s.now().UTC()
	fileName := fmt.Sprintf("xray-panel-backup-%s.db.gz", now.Format("20060102-150405"))
	sentAt := now.Format(time.RFC3339)

	var payload []byte
	err := s.backuper.WithSnapshot(ctx, true, func(r io.Reader, size int64) error {
		if size > telegramBackupMaxBytes {
			return fmt.Errorf("%w: compressed backup size (%d bytes) exceeds Telegram 50MB limit", domain.ErrBackupTooLarge, size)
		}
		data, readErr := io.ReadAll(io.LimitReader(r, telegramBackupMaxBytes+1))
		if readErr != nil {
			return fmt.Errorf("read backup snapshot failed: %w", readErr)
		}
		if len(data) > telegramBackupMaxBytes {
			return fmt.Errorf("%w: compressed backup exceeds Telegram 50MB limit", domain.ErrBackupTooLarge)
		}
		payload = data
		return nil
	})
	if err != nil {
		s.persistLastError(ctx, err.Error())
		s.recordAudit(ctx, operator, clientIP, domain.ActionBackupTelegram, fileName,
			fmt.Sprintf("生成 Telegram 热备快照失败: %v", err), "FAILED")
		return nil, err
	}

	caption := fmt.Sprintf(
		"🗄️ Xray Panel SQLite 热备份\n文件: %s\n大小: %s\n时间: %s\n路径: %s",
		fileName,
		formatBackupBytes(int64(len(payload))),
		sentAt,
		s.backuper.DBPath(),
	)

	if err := s.botSender.SendDocument(ctx, fileName, payload, caption); err != nil {
		s.persistLastError(ctx, err.Error())
		s.recordAudit(ctx, operator, clientIP, domain.ActionBackupTelegram, fileName,
			fmt.Sprintf("推送热备至 Telegram 失败 (%s): %v", formatBackupBytes(int64(len(payload))), err), "FAILED")
		return nil, fmt.Errorf("send backup document to telegram failed: %w", err)
	}

	s.persistLastSuccess(ctx, sentAt, int64(len(payload)))
	s.recordAudit(ctx, operator, clientIP, domain.ActionBackupTelegram, fileName,
		fmt.Sprintf("推送热备至 Telegram 成功 (%s, %s)", fileName, formatBackupBytes(int64(len(payload)))), "SUCCESS")

	return &domain.BackupTelegramResult{
		Message:   "备份已成功推送至 Telegram",
		FileName:  fileName,
		SizeBytes: int64(len(payload)),
		SentAt:    sentAt,
	}, nil
}

// VerifyBackup validates an uploaded .db or .db.gz stream in read-only mode and records an audit entry.
func (s *BackupService) VerifyBackup(ctx context.Context, r io.Reader, fileName, operator, clientIP string) (*domain.BackupVerifyResult, error) {
	if s.backuper == nil {
		return nil, errors.New("backup adapter is not initialized")
	}

	target := strings.TrimSpace(fileName)
	if target == "" {
		target = "uploaded-backup"
	}

	res, err := s.backuper.VerifyBackup(ctx, r)
	if err != nil {
		s.recordAudit(ctx, operator, clientIP, domain.ActionBackupVerify, target,
			fmt.Sprintf("校验备份文件失败: %v", err), "FAILED")
		return nil, err
	}

	// 物理防呆：确保切片永远序列化为 [] 而非 null
	if res.MissingTables == nil {
		res.MissingTables = make([]string, 0)
	}
	if res.RestoreSteps == nil {
		res.RestoreSteps = domain.BuildRestoreSteps(s.backuper.DBPath(), res.Compressed)
	}

	status := "SUCCESS"
	if !res.Valid {
		status = "FAILED"
	}
	s.recordAudit(ctx, operator, clientIP, domain.ActionBackupVerify, target,
		fmt.Sprintf("校验备份文件完成 (valid=%t, integrity=%s, raw=%s, users=%d, inbounds=%d, nodes=%d)",
			res.Valid, res.IntegrityCheck, formatBackupBytes(res.RawSizeBytes),
			res.Tables.Users, res.Tables.Inbounds, res.Tables.Nodes),
		status,
	)
	return res, nil
}

// RunScheduledTelegramBackup checks schedule settings and sends a backup if enabled and due.
// It returns (true, nil) when a backup was sent, (false, nil) when skipped, or (false, err) on send failure.
func (s *BackupService) RunScheduledTelegramBackup(ctx context.Context) (bool, error) {
	if s.backuper == nil || s.settingRepo == nil {
		return false, nil
	}
	if s.botSender == nil || !s.botSender.IsConfigured() {
		return false, nil
	}

	settings, err := s.settingRepo.GetAll(ctx)
	if err != nil {
		return false, fmt.Errorf("load settings for scheduled backup failed: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(settings[domain.SettingBackupTGEnabled]), "true") {
		return false, nil
	}

	interval := time.Duration(parseBackupIntervalHours(settings[domain.SettingBackupTGIntervalHours])) * time.Hour
	if lastSentStr := strings.TrimSpace(settings[domain.SettingBackupLastSentAt]); lastSentStr != "" {
		if lastSent, parseErr := time.Parse(time.RFC3339, lastSentStr); parseErr == nil {
			if s.now().Sub(lastSent) < interval {
				return false, nil
			}
		}
	}

	_, err = s.SendToTelegram(ctx, "system", "127.0.0.1")
	if err != nil {
		if errors.Is(err, domain.ErrBackupInProgress) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (s *BackupService) persistLastSuccess(ctx context.Context, sentAt string, sizeBytes int64) {
	if s.settingRepo == nil {
		return
	}
	pCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	if err := s.settingRepo.Set(pCtx, domain.SettingBackupLastSentAt, sentAt); err != nil {
		slog.Warn("failed to persist backup_last_sent_at", slog.Any("error", err))
	}
	if err := s.settingRepo.Set(pCtx, domain.SettingBackupLastSize, strconv.FormatInt(sizeBytes, 10)); err != nil {
		slog.Warn("failed to persist backup_last_size", slog.Any("error", err))
	}
	if err := s.settingRepo.Set(pCtx, domain.SettingBackupLastError, ""); err != nil {
		slog.Warn("failed to clear backup_last_error", slog.Any("error", err))
	}
}

func (s *BackupService) persistLastError(ctx context.Context, errMsg string) {
	if s.settingRepo == nil {
		return
	}
	pCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	if err := s.settingRepo.Set(pCtx, domain.SettingBackupLastError, errMsg); err != nil {
		slog.Warn("failed to persist backup_last_error", slog.Any("error", err))
	}
}

func (s *BackupService) recordAudit(ctx context.Context, operator, ip, action, target, details, status string) {
	if s.auditSvc == nil {
		return
	}
	if strings.TrimSpace(operator) == "" {
		operator = "admin"
	}
	if strings.TrimSpace(ip) == "" {
		ip = "127.0.0.1"
	}
	aCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()

	if err := s.auditSvc.Record(aCtx, operator, ip, action, target, details, status); err != nil {
		slog.Warn("failed to record backup audit log",
			slog.String("action", action),
			slog.String("target", target),
			slog.Any("error", err),
		)
	}
}
