package cron

import (
	"context"
	"log/slog"
	"time"

	"panel/internal/app"
	"panel/internal/pkg/safego"
)

const (
	defaultBackupCheckInterval = 10 * time.Minute
	defaultBackupRunTimeout    = 2 * time.Minute
)

var _ app.Service = (*BackupSyncJob)(nil)

// ScheduledBackupRunner defines the minimal backup service contract needed by BackupSyncJob.
type ScheduledBackupRunner interface {
	RunScheduledTelegramBackup(ctx context.Context) (bool, error)
}

// BackupSyncJob periodically checks whether a scheduled Telegram database backup is due.
type BackupSyncJob struct {
	runner   ScheduledBackupRunner
	interval time.Duration
}

// NewBackupSyncJob creates a new BackupSyncJob. Defaults to checking every 10 minutes.
func NewBackupSyncJob(runner ScheduledBackupRunner, interval time.Duration) *BackupSyncJob {
	if interval <= 0 {
		interval = defaultBackupCheckInterval
	}
	return &BackupSyncJob{
		runner:   runner,
		interval: interval,
	}
}

// Start runs the periodic backup check loop until ctx is canceled.
func (j *BackupSyncJob) Start(ctx context.Context) error {
	slog.Info("Backup sync job started", slog.Duration("interval", j.interval))

	ticker := time.NewTicker(j.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			slog.Info("Backup sync job received stop signal, shutting down cleanly")
			return nil
		case <-ticker.C:
			j.runOnce(ctx)
		}
	}
}

func (j *BackupSyncJob) runOnce(ctx context.Context) {
	defer safego.Recover("backup-sync-tick", nil)
	if j.runner == nil || ctx.Err() != nil {
		return
	}
	runCtx, cancel := context.WithTimeout(ctx, defaultBackupRunTimeout)
	defer cancel()

	sent, err := j.runner.RunScheduledTelegramBackup(runCtx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Warn("Scheduled Telegram database backup failed", slog.String("error", err.Error()))
		}
		return
	}
	if sent {
		slog.Info("Scheduled Telegram database backup completed successfully")
	}
}
