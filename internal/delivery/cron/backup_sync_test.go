package cron

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/domain"
	"panel/internal/service"
)

type stubBackupRunner struct {
	calls atomic.Int32
	sent  bool
	err   error
	onRun func()
}

func (s *stubBackupRunner) RunScheduledTelegramBackup(ctx context.Context) (bool, error) {
	s.calls.Add(1)
	if s.onRun != nil {
		s.onRun()
	}
	return s.sent, s.err
}

func TestBackupSyncJob_StartTicksAndGracefulShutdown(t *testing.T) {
	ranCh := make(chan struct{}, 4)
	runner := &stubBackupRunner{
		sent: true,
		onRun: func() {
			select {
			case ranCh <- struct{}{}:
			default:
			}
		},
	}

	job := NewBackupSyncJob(runner, 15*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- job.Start(ctx)
	}()

	select {
	case <-ranCh:
	case <-time.After(1 * time.Second):
		cancel()
		t.Fatal("BackupSyncJob did not trigger within timeout")
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected nil error on clean shutdown, got %v", err)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("BackupSyncJob did not exit cleanly after ctx cancel")
	}
}

func TestBackupSyncJob_SurvivesTransientErrors(t *testing.T) {
	runner := &stubBackupRunner{
		err: errors.New("telegram temporary 502"),
	}
	job := NewBackupSyncJob(runner, 10*time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- job.Start(ctx)
	}()

	deadline := time.After(1 * time.Second)
	for runner.calls.Load() < 2 {
		select {
		case <-deadline:
			cancel()
			t.Fatalf("expected job to keep ticking after transient error, got %d calls", runner.calls.Load())
		case <-time.After(5 * time.Millisecond):
		}
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("expected nil error on cancel, got %v", err)
	}
}

type cronSettingRepo struct {
	mu   sync.Mutex
	data map[string]string
}

func (r *cronSettingRepo) Get(ctx context.Context, key string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if v, ok := r.data[key]; ok {
		return v, nil
	}
	return "", domain.ErrNotFound
}

func (r *cronSettingRepo) Set(ctx context.Context, key, val string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.data[key] = val
	return nil
}

func (r *cronSettingRepo) GetAll(ctx context.Context) (map[string]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make(map[string]string, len(r.data))
	for k, v := range r.data {
		cp[k] = v
	}
	return cp, nil
}

type cronBackuper struct{}

func (b *cronBackuper) DBPath() string    { return "data/panel.db" }
func (b *cronBackuper) IsMemory() bool    { return false }
func (b *cronBackuper) DBFileSize() int64 { return 1024 }
func (b *cronBackuper) WithSnapshot(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error {
	payload := []byte("backup-payload")
	return consume(bytes.NewReader(payload), int64(len(payload)))
}
func (b *cronBackuper) VerifyBackup(ctx context.Context, r io.Reader) (*domain.BackupVerifyResult, error) {
	return nil, nil
}

type cronBotSender struct {
	configured bool
	sends      atomic.Int32
}

func (b *cronBotSender) IsConfigured() bool { return b.configured }
func (b *cronBotSender) SendDocument(ctx context.Context, fileName string, data []byte, caption string) error {
	b.sends.Add(1)
	return nil
}

func TestBackupSyncJob_DeduplicatesSendsAcrossTicks(t *testing.T) {
	repo := &cronSettingRepo{data: map[string]string{
		domain.SettingBackupTGEnabled:       "true",
		domain.SettingBackupTGIntervalHours: "24",
	}}
	bot := &cronBotSender{configured: true}
	svc := service.NewBackupService(&cronBackuper{}, repo, bot, nil)

	job := NewBackupSyncJob(svc, 15*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- job.Start(ctx)
	}()

	time.Sleep(80 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("job exited with error: %v", err)
	}

	if got := bot.sends.Load(); got != 1 {
		t.Fatalf("expected exactly 1 backup send within 24h interval across multiple ticks, got %d", got)
	}
}
