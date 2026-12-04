package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"
)

type fakeBackupBotSender struct {
	mu         sync.Mutex
	configured bool
	sendErr    error
	sentFiles  []string
}

func (f *fakeBackupBotSender) IsConfigured() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.configured
}

func (f *fakeBackupBotSender) SendDocument(ctx context.Context, fileName string, data []byte, caption string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.configured {
		return domain.ErrTelegramNotConfigured
	}
	if f.sendErr != nil {
		return f.sendErr
	}
	f.sentFiles = append(f.sentFiles, fileName)
	return nil
}

type blockingBackuper struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingBackuper) DBPath() string    { return "data/panel.db" }
func (b *blockingBackuper) IsMemory() bool    { return false }
func (b *blockingBackuper) DBFileSize() int64 { return 512 }
func (b *blockingBackuper) WithSnapshot(ctx context.Context, compressGzip bool, consume func(r io.Reader, size int64) error) error {
	close(b.started)
	<-b.release
	payload := []byte("blocked-backup")
	return consume(bytes.NewReader(payload), int64(len(payload)))
}
func (b *blockingBackuper) VerifyBackup(ctx context.Context, r io.Reader) (*domain.BackupVerifyResult, error) {
	return nil, nil
}

func setupBackupTestRouter(t *testing.T, bot *fakeBackupBotSender) (http.Handler, string, *repository.SQLitePool) {
	t.Helper()
	t.Setenv("PANEL_INIT_PASSWORD", "HTTP-Backup-Pass-2026!")

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	pool, err := repository.InitSQLitePool(dbPath)
	if err != nil {
		t.Fatalf("InitSQLitePool failed: %v", err)
	}
	t.Cleanup(func() { _ = pool.Close() })

	ctx := context.Background()
	userRepo := repository.NewUserRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	if err := userRepo.Create(ctx, &domain.User{
		UUID:     "33333333-3333-4333-8333-333333333333",
		Email:    "http-backup@example.com",
		SubToken: "http-backup-sub-1",
		Enabled:  true,
	}); err != nil {
		t.Fatalf("seed user failed: %v", err)
	}

	settingRepo := repository.NewSettingRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	adminRepo := repository.NewAdminRepository(pool.WriteDB)
	auditRepo := repository.NewGormAuditLogRepository(pool.WriteDB).WithReadDB(pool.ReadDB)
	auditSvc := service.NewAuditLogService(auditRepo)

	const jwtSecret = "backup-test-jwt-secret"
	authSvc := service.NewAuthService(adminRepo, jwtSecret, auditSvc)
	settingSvc := service.NewSettingService(settingRepo, nil, nil, nil, auditSvc)
	backupAdapter := repository.NewSQLiteBackupAdapter(pool.WriteDB, dbPath)
	backupSvc := service.NewBackupService(backupAdapter, settingRepo, bot, auditSvc)

	handlers := &deliveryHTTP.Handlers{
		Auth:    deliveryHTTP.NewAuthHandler(authSvc),
		Setting: deliveryHTTP.NewSettingHandler(settingSvc),
		Backup:  deliveryHTTP.NewBackupHandler(backupSvc),
		Sub:     deliveryHTTP.NewSubHandler(service.NewSubService(userRepo, repository.NewInboundRepository(pool.WriteDB), settingRepo)),
	}
	router := deliveryHTTP.SetupRouter(handlers, jwtSecret, nil)

	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	return router, token, pool
}

func buildMultipartUpload(t *testing.T, fieldName, fileName string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("CreateFormFile failed: %v", err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatalf("part.Write failed: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("writer.Close failed: %v", err)
	}
	return &body, writer.FormDataContentType()
}

func TestBackupHandler_RequiresJWTAuth(t *testing.T) {
	router, _, _ := setupBackupTestRouter(t, &fakeBackupBotSender{})

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/backup/status"},
		{http.MethodGet, "/api/backup/download"},
		{http.MethodPost, "/api/backup/telegram"},
		{http.MethodPost, "/api/backup/verify"},
	}
	for _, ep := range endpoints {
		req := httptest.NewRequest(ep.method, ep.path, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated %s %s, got %d", ep.method, ep.path, w.Code)
		}
	}
}

func TestBackupHandler_EndToEndStatusDownloadTelegramVerifyAndSettings(t *testing.T) {
	bot := &fakeBackupBotSender{configured: false}
	router, token, _ := setupBackupTestRouter(t, bot)

	authHeader := "Bearer " + token

	// 1. GET /api/backup/status
	req := httptest.NewRequest(http.MethodGet, "/api/backup/status", nil)
	req.Header.Set("Authorization", authHeader)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/backup/status expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", w.Header().Get("Cache-Control"))
	}
	var statusResp domain.BackupStatus
	if err := json.Unmarshal(w.Body.Bytes(), &statusResp); err != nil {
		t.Fatalf("unmarshal status failed: %v", err)
	}
	if statusResp.IsMemory || statusResp.DBSizeBytes <= 0 || statusResp.TelegramConfigured || statusResp.IntervalHours != 24 || statusResp.RestoreCommand == "" {
		t.Fatalf("unexpected status response: %+v", statusResp)
	}

	// 2. POST /api/backup/telegram when unconfigured -> 400
	req = httptest.NewRequest(http.MethodPost, "/api/backup/telegram", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when TG unconfigured, got %d: %s", w.Code, w.Body.String())
	}

	// 3. POST /api/backup/telegram when configured -> 200
	bot.mu.Lock()
	bot.configured = true
	bot.mu.Unlock()
	req = httptest.NewRequest(http.MethodPost, "/api/backup/telegram", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for POST /api/backup/telegram, got %d: %s", w.Code, w.Body.String())
	}
	var tgResp domain.BackupTelegramResult
	if err := json.Unmarshal(w.Body.Bytes(), &tgResp); err != nil {
		t.Fatalf("unmarshal telegram response failed: %v", err)
	}
	if tgResp.Message == "" || !strings.HasSuffix(tgResp.FileName, ".db.gz") || tgResp.SizeBytes <= 0 || tgResp.SentAt == "" {
		t.Fatalf("unexpected telegram response: %+v", tgResp)
	}

	// 4. GET /api/backup/download (default gz)
	req = httptest.NewRequest(http.MethodGet, "/api/backup/download", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/backup/download expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store on download, got %q", w.Header().Get("Cache-Control"))
	}
	if w.Header().Get("Content-Type") != "application/gzip" {
		t.Fatalf("expected Content-Type: application/gzip, got %q", w.Header().Get("Content-Type"))
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.HasPrefix(cd, `attachment; filename="xray-panel-backup-`) || !strings.HasSuffix(cd, `.db.gz"`) {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	gzSnapshot := append([]byte(nil), w.Body.Bytes()...)

	// 5. GET /api/backup/download?format=db
	req = httptest.NewRequest(http.MethodGet, "/api/backup/download?format=db", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/backup/download?format=db expected 200, got %d", w.Code)
	}
	if w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("expected Content-Type: application/octet-stream, got %q", w.Header().Get("Content-Type"))
	}
	if !strings.HasSuffix(w.Header().Get("Content-Disposition"), `.db"`) {
		t.Fatalf("expected .db filename in Content-Disposition, got %q", w.Header().Get("Content-Disposition"))
	}

	// 6. POST /api/backup/verify with downloaded .db.gz
	mpBody, mpCT := buildMultipartUpload(t, "file", "backup.db.gz", gzSnapshot)
	req = httptest.NewRequest(http.MethodPost, "/api/backup/verify", mpBody)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", mpCT)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/backup/verify expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"missingTables":[]`) {
		t.Fatalf("expected missingTables to serialize as [], got: %s", w.Body.String())
	}
	var verifyResp domain.BackupVerifyResult
	if err := json.Unmarshal(w.Body.Bytes(), &verifyResp); err != nil {
		t.Fatalf("unmarshal verify response failed: %v", err)
	}
	if !verifyResp.Valid || !verifyResp.Compressed || verifyResp.IntegrityCheck != "ok" || verifyResp.Tables.Users != 1 || verifyResp.Tables.AdminUsers != 1 {
		t.Fatalf("unexpected verify response: %+v", verifyResp)
	}

	// 7. POST /api/backup/verify with corrupt file -> 400
	badBody, badCT := buildMultipartUpload(t, "file", "bad.db", []byte("not a sqlite file"))
	req = httptest.NewRequest(http.MethodPost, "/api/backup/verify", badBody)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", badCT)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for corrupt backup upload, got %d: %s", w.Code, w.Body.String())
	}

	// 8. POST /api/backup/verify with oversized (>10MB) upload -> 400
	bigBody, bigCT := buildMultipartUpload(t, "file", "huge.db", make([]byte, 11<<20))
	req = httptest.NewRequest(http.MethodPost, "/api/backup/verify", bigBody)
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", bigCT)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for >10MB upload, got %d: %s", w.Code, w.Body.String())
	}

	// 9. POST /api/settings validates backup_tg_interval_hours with 400
	req = httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"backup_tg_interval_hours":"999"}`))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for out-of-range backup_tg_interval_hours, got %d: %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(`{"backup_tg_enabled":"true","backup_tg_interval_hours":"12"}`))
	req.Header.Set("Authorization", authHeader)
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid backup settings, got %d: %s", w.Code, w.Body.String())
	}
}

func TestBackupHandler_Conflict409WhenBackupInProgress(t *testing.T) {
	blk := &blockingBackuper{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	bot := &fakeBackupBotSender{configured: true}
	backupSvc := service.NewBackupService(blk, nil, bot, nil)
	handlers := &deliveryHTTP.Handlers{
		Backup: deliveryHTTP.NewBackupHandler(backupSvc),
		Sub:    deliveryHTTP.NewSubHandler(service.NewSubService(&mockSubUserRepo{}, &mockSubInboundRepo{}, &mockSubSettingRepo{})),
	}
	router := deliveryHTTP.SetupRouter(handlers, "conflict-secret", nil)
	token, err := middleware.GenerateToken("admin", "conflict-secret", time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	authHeader := "Bearer " + token

	firstDone := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodGet, "/api/backup/download", nil)
		req.Header.Set("Authorization", authHeader)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		firstDone <- w.Code
	}()

	select {
	case <-blk.started:
	case code := <-firstDone:
		t.Fatalf("first download exited unexpectedly before blocking with status %d", code)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first backup download to start")
	}

	// Concurrent download -> 409
	req2 := httptest.NewRequest(http.MethodGet, "/api/backup/download", nil)
	req2.Header.Set("Authorization", authHeader)
	w2 := httptest.NewRecorder()
	router.ServeHTTP(w2, req2)
	if w2.Code != http.StatusConflict {
		t.Fatalf("expected 409 on concurrent download, got %d: %s", w2.Code, w2.Body.String())
	}

	// Concurrent telegram send -> 409
	req3 := httptest.NewRequest(http.MethodPost, "/api/backup/telegram", nil)
	req3.Header.Set("Authorization", authHeader)
	w3 := httptest.NewRecorder()
	router.ServeHTTP(w3, req3)
	if w3.Code != http.StatusConflict {
		t.Fatalf("expected 409 on concurrent telegram send, got %d: %s", w3.Code, w3.Body.String())
	}

	close(blk.release)
	if code := <-firstDone; code != http.StatusOK {
		t.Fatalf("expected first download to succeed with 200, got %d", code)
	}
}
