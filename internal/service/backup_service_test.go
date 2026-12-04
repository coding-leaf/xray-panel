package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"panel/internal/domain"
)

type mockSQLiteBackuper struct {
	dbPath     string
	isMemory   bool
	dbSize     int64
	snapshotFn func(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error
	verifyFn   func(ctx context.Context, r io.Reader) (*domain.BackupVerifyResult, error)
}

func (m *mockSQLiteBackuper) DBPath() string    { return m.dbPath }
func (m *mockSQLiteBackuper) IsMemory() bool    { return m.isMemory }
func (m *mockSQLiteBackuper) DBFileSize() int64 { return m.dbSize }
func (m *mockSQLiteBackuper) WithSnapshot(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error {
	if m.snapshotFn != nil {
		return m.snapshotFn(ctx, compressGzip, consume)
	}
	payload := []byte("sqlite-backup-bytes")
	return consume(bytes.NewReader(payload), int64(len(payload)))
}
func (m *mockSQLiteBackuper) VerifyBackup(ctx context.Context, r io.Reader) (*domain.BackupVerifyResult, error) {
	if m.verifyFn != nil {
		return m.verifyFn(ctx, r)
	}
	return &domain.BackupVerifyResult{
		Valid:          true,
		Compressed:     true,
		RawSizeBytes:   4096,
		IntegrityCheck: "ok",
		MissingTables:  nil, // intentionally nil to verify service normalizes to []
		RestoreSteps:   nil,
		Tables:         domain.BackupTableCounts{Users: 3, Inbounds: 2, Nodes: 1, Settings: 5, AdminUsers: 1},
	}, nil
}

type mockBackupBotSender struct {
	mu         sync.Mutex
	configured bool
	sendErr    error
	sentFiles  []string
	sentSizes  []int
	captions   []string
}

func (m *mockBackupBotSender) IsConfigured() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.configured
}

func (m *mockBackupBotSender) SendDocument(ctx context.Context, fileName string, data []byte, caption string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.configured {
		return domain.ErrTelegramNotConfigured
	}
	if m.sendErr != nil {
		return m.sendErr
	}
	m.sentFiles = append(m.sentFiles, fileName)
	m.sentSizes = append(m.sentSizes, len(data))
	m.captions = append(m.captions, caption)
	return nil
}

type mockBackupAuditRepo struct {
	mu   sync.Mutex
	logs []*domain.AuditLog
}

func (m *mockBackupAuditRepo) Create(ctx context.Context, log *domain.AuditLog) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *log
	m.logs = append(m.logs, &cp)
	return nil
}

func (m *mockBackupAuditRepo) List(ctx context.Context, offset, limit int, action, operator, keyword string) ([]domain.AuditLog, int64, error) {
	return nil, 0, nil
}

func (m *mockBackupAuditRepo) Prune(ctx context.Context, maxKeep int) error { return nil }
func (m *mockBackupAuditRepo) Clear(ctx context.Context) error              { return nil }

func TestBackupService_GetStatus(t *testing.T) {
	settingRepo := &mockSettingRepo{data: map[string]string{
		domain.SettingBackupTGEnabled:       "true",
		domain.SettingBackupTGIntervalHours: "12",
		domain.SettingBackupLastSentAt:      "2026-12-04T01:02:03Z",
		domain.SettingBackupLastError:       "",
		domain.SettingBackupLastSize:        "8192",
	}}
	backuper := &mockSQLiteBackuper{dbPath: "/var/lib/xray-panel/panel.db", dbSize: 65536}
	bot := &mockBackupBotSender{configured: true}

	svc := NewBackupService(backuper, settingRepo, bot, nil)
	status, err := svc.GetStatus(context.Background())
	if err != nil {
		t.Fatalf("GetStatus failed: %v", err)
	}
	if status.DBPath != "/var/lib/xray-panel/panel.db" || status.DBSizeBytes != 65536 || status.IsMemory {
		t.Fatalf("unexpected DB status fields: %+v", status)
	}
	if !status.TelegramConfigured || !status.ScheduleEnabled || status.IntervalHours != 12 {
		t.Fatalf("unexpected schedule fields: %+v", status)
	}
	if status.LastSentAt != "2026-12-04T01:02:03Z" || status.LastSizeBytes != 8192 || status.LastError != "" {
		t.Fatalf("unexpected last backup telemetry: %+v", status)
	}
	if !strings.Contains(status.RestoreCommand, "/var/lib/xray-panel/panel.db") {
		t.Fatalf("expected restoreCommand to reference dbPath, got %q", status.RestoreCommand)
	}
}

func TestBackupService_DownloadSnapshot_FormatsConcurrencyAndAudit(t *testing.T) {
	fixedTime := time.Date(2026, 12, 4, 8, 30, 45, 0, time.UTC)
	auditRepo := &mockBackupAuditRepo{}
	auditSvc := NewAuditLogService(auditRepo)
	backuper := &mockSQLiteBackuper{dbPath: "data/panel.db", dbSize: 1024}

	svc := NewBackupService(backuper, &mockSettingRepo{data: map[string]string{}}, nil, auditSvc).
		WithNowFunc(func() time.Time { return fixedTime })

	// 1. Default format -> gz
	var gotName, gotCT string
	var gotBytes []byte
	err := svc.DownloadSnapshot(context.Background(), "", "admin", "10.0.0.1", func(fileName, contentType string, size int64, r io.Reader) error {
		gotName = fileName
		gotCT = contentType
		gotBytes, _ = io.ReadAll(r)
		return nil
	})
	if err != nil {
		t.Fatalf("DownloadSnapshot(gz) failed: %v", err)
	}
	if gotName != "xray-panel-backup-20261204-083045.db.gz" || gotCT != "application/gzip" || len(gotBytes) == 0 {
		t.Fatalf("unexpected gz download metadata: name=%q ct=%q len=%d", gotName, gotCT, len(gotBytes))
	}

	// 2. Raw db format
	err = svc.DownloadSnapshot(context.Background(), "db", "admin", "10.0.0.1", func(fileName, contentType string, size int64, r io.Reader) error {
		gotName = fileName
		gotCT = contentType
		return nil
	})
	if err != nil {
		t.Fatalf("DownloadSnapshot(db) failed: %v", err)
	}
	if gotName != "xray-panel-backup-20261204-083045.db" || gotCT != "application/octet-stream" {
		t.Fatalf("unexpected db download metadata: name=%q ct=%q", gotName, gotCT)
	}

	// 3. Invalid format
	if err := svc.DownloadSnapshot(context.Background(), "zip", "admin", "10.0.0.1", nil); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid format, got %v", err)
	}

	// 4. Concurrency guard returns ErrBackupInProgress
	started := make(chan struct{})
	release := make(chan struct{})
	backuper.snapshotFn = func(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error {
		close(started)
		<-release
		return consume(bytes.NewReader([]byte("ok")), 2)
	}

	firstDone := make(chan error, 1)
	go func() {
		firstDone <- svc.DownloadSnapshot(context.Background(), "gz", "admin", "10.0.0.1", func(fileName, contentType string, size int64, r io.Reader) error {
			_, _ = io.Copy(io.Discard, r)
			return nil
		})
	}()
	<-started

	secondErr := svc.DownloadSnapshot(context.Background(), "gz", "admin", "10.0.0.1", nil)
	if !errors.Is(secondErr, domain.ErrBackupInProgress) {
		t.Fatalf("expected ErrBackupInProgress on concurrent backup, got %v", secondErr)
	}
	close(release)
	if err := <-firstDone; err != nil {
		t.Fatalf("first backup failed: %v", err)
	}

	auditRepo.mu.Lock()
	defer auditRepo.mu.Unlock()
	if len(auditRepo.logs) < 3 || auditRepo.logs[0].Action != domain.ActionBackupDownload {
		t.Fatalf("expected backup download audit logs, got %d logs", len(auditRepo.logs))
	}
}

func TestBackupService_SendToTelegram_PersistsTelemetryAndHandlesErrors(t *testing.T) {
	fixedTime := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	settingRepo := &mockSettingRepo{data: map[string]string{
		domain.SettingBackupLastError: "old error",
	}}
	backuper := &mockSQLiteBackuper{dbPath: "data/panel.db"}
	bot := &mockBackupBotSender{configured: false}
	auditRepo := &mockBackupAuditRepo{}
	auditSvc := NewAuditLogService(auditRepo)

	svc := NewBackupService(backuper, settingRepo, bot, auditSvc).
		WithNowFunc(func() time.Time { return fixedTime })

	// 1. Unconfigured Telegram -> ErrTelegramNotConfigured
	if _, err := svc.SendToTelegram(context.Background(), "admin", "127.0.0.1"); !errors.Is(err, domain.ErrTelegramNotConfigured) {
		t.Fatalf("expected ErrTelegramNotConfigured, got %v", err)
	}

	// 2. Configured & succeeds -> persists sent_at/size and clears last_error
	bot.configured = true
	res, err := svc.SendToTelegram(context.Background(), "admin", "127.0.0.1")
	if err != nil {
		t.Fatalf("SendToTelegram failed: %v", err)
	}
	if res.FileName != "xray-panel-backup-20261204-090000.db.gz" || res.SentAt != "2026-12-04T09:00:00Z" || res.SizeBytes <= 0 {
		t.Fatalf("unexpected telegram result: %+v", res)
	}
	if settingRepo.data[domain.SettingBackupLastSentAt] != "2026-12-04T09:00:00Z" {
		t.Fatalf("expected backup_last_sent_at persisted, got %q", settingRepo.data[domain.SettingBackupLastSentAt])
	}
	if settingRepo.data[domain.SettingBackupLastError] != "" {
		t.Fatalf("expected backup_last_error cleared on success, got %q", settingRepo.data[domain.SettingBackupLastError])
	}
	if settingRepo.data[domain.SettingBackupLastSize] == "" {
		t.Fatalf("expected backup_last_size persisted")
	}

	// 3. Telegram failure persists backup_last_error without overwriting last_sent_at
	bot.sendErr = errors.New("telegram network timeout")
	if _, err := svc.SendToTelegram(context.Background(), "admin", "127.0.0.1"); err == nil {
		t.Fatalf("expected error on telegram failure")
	}
	if !strings.Contains(settingRepo.data[domain.SettingBackupLastError], "telegram network timeout") {
		t.Fatalf("expected backup_last_error persisted, got %q", settingRepo.data[domain.SettingBackupLastError])
	}
	if settingRepo.data[domain.SettingBackupLastSentAt] != "2026-12-04T09:00:00Z" {
		t.Fatalf("expected previous backup_last_sent_at preserved on failure")
	}
}

func TestBackupService_VerifyBackup_NormalizesSlicesAndAudits(t *testing.T) {
	backuper := &mockSQLiteBackuper{dbPath: "data/panel.db"}
	auditRepo := &mockBackupAuditRepo{}
	svc := NewBackupService(backuper, nil, nil, NewAuditLogService(auditRepo))

	res, err := svc.VerifyBackup(context.Background(), strings.NewReader("mock"), "test.db.gz", "admin", "127.0.0.1")
	if err != nil {
		t.Fatalf("VerifyBackup failed: %v", err)
	}
	if res.MissingTables == nil || res.RestoreSteps == nil {
		t.Fatalf("expected non-nil slices, got missing=%#v steps=%#v", res.MissingTables, res.RestoreSteps)
	}
	auditRepo.mu.Lock()
	defer auditRepo.mu.Unlock()
	if len(auditRepo.logs) != 1 || auditRepo.logs[0].Action != domain.ActionBackupVerify {
		t.Fatalf("expected 1 BACKUP_VERIFY audit log, got %+v", auditRepo.logs)
	}
}

func TestBackupService_RunScheduledTelegramBackup(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	settingRepo := &mockSettingRepo{data: map[string]string{
		domain.SettingBackupTGEnabled:       "false",
		domain.SettingBackupTGIntervalHours: "6",
	}}
	backuper := &mockSQLiteBackuper{dbPath: "data/panel.db"}
	bot := &mockBackupBotSender{configured: false}

	svc := NewBackupService(backuper, settingRepo, bot, nil).
		WithNowFunc(func() time.Time { return now })

	// 1. Skips silently when TG not configured
	sent, err := svc.RunScheduledTelegramBackup(context.Background())
	if err != nil || sent {
		t.Fatalf("expected silent skip when TG unconfigured, got sent=%v err=%v", sent, err)
	}

	// 2. Skips silently when schedule disabled
	bot.configured = true
	sent, err = svc.RunScheduledTelegramBackup(context.Background())
	if err != nil || sent {
		t.Fatalf("expected silent skip when schedule disabled, got sent=%v err=%v", sent, err)
	}

	// 3. Sends immediately when enabled and never sent before
	settingRepo.data[domain.SettingBackupTGEnabled] = "true"
	sent, err = svc.RunScheduledTelegramBackup(context.Background())
	if err != nil || !sent {
		t.Fatalf("expected first scheduled backup to send, got sent=%v err=%v", sent, err)
	}

	// 4. Skips 3 hours later (< 6h interval)
	now = now.Add(3 * time.Hour)
	sent, err = svc.RunScheduledTelegramBackup(context.Background())
	if err != nil || sent {
		t.Fatalf("expected skip before interval elapsed, got sent=%v err=%v", sent, err)
	}

	// 5. Sends again after 6 hours elapsed
	now = now.Add(3 * time.Hour)
	sent, err = svc.RunScheduledTelegramBackup(context.Background())
	if err != nil || !sent {
		t.Fatalf("expected second scheduled backup after 6h, got sent=%v err=%v", sent, err)
	}
	if len(bot.sentFiles) != 2 {
		t.Fatalf("expected 2 telegram backup sends, got %d", len(bot.sentFiles))
	}
}
