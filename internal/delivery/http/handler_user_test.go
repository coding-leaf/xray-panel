package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	deliveryHTTP "panel/internal/delivery/http"
	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/glebarez/sqlite"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupUserHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_handler_user.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open sqlite test db: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() {
			_ = sqlDB.Close()
		})
	}
	if err := db.AutoMigrate(&domain.User{}, &domain.Ticket{}, &domain.TrafficLog{}, &domain.AuditLog{}, &domain.AdminUser{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	return db
}

func makeTestAdminJWT(secret string) string {
	claims := jwt.MapClaims{
		"sub":      "admin",
		"username": "admin",
		"exp":      time.Now().Add(time.Hour).Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	tokenStr, _ := token.SignedString([]byte(secret))
	return tokenStr
}

func TestUserHandler_BatchDelete(t *testing.T) {
	db := setupUserHandlerTestDB(t)
	userRepo := repository.NewUserRepository(db)
	ticketRepo := repository.NewTicketRepository(db)
	trafficLogRepo := repository.NewGormTrafficLogRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)
	adminRepo := repository.NewAdminRepository(db)
	settingRepo := repository.NewSettingRepository(db)
	if err := adminRepo.Create(context.Background(), &domain.AdminUser{
		Username:     "admin",
		PasswordHash: "test-hash",
		TokenVersion: 0,
	}); err != nil {
		t.Fatalf("seed admin failed: %v", err)
	}

	userSvc := service.NewUserService(userRepo, nil, trafficLogRepo, nil, nil).
		WithTicketRepo(ticketRepo)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	handlers := &deliveryHTTP.Handlers{
		Auth:     deliveryHTTP.NewAuthHandler(service.NewAuthService(adminRepo, "test-secret")),
		User:     deliveryHTTP.NewUserHandler(userSvc, nil, auditSvc),
		Setting:  deliveryHTTP.NewSettingHandler(service.NewSettingService(settingRepo, nil, nil, nil)),
		AuditLog: deliveryHTTP.NewAuditLogHandler(auditSvc),
	}
	router := deliveryHTTP.SetupRouter(handlers, "test-secret", nil)
	adminToken := makeTestAdminJWT("test-secret")
	ctx := context.Background()

	u1 := &domain.User{Email: "u1@example.com", UUID: "11111111-1111-4111-8111-111111111111", SubToken: "tok-u1-123456", Enabled: true}
	u2 := &domain.User{Email: "u2@example.com", UUID: "22222222-2222-4222-8222-222222222222", SubToken: "tok-u2-123456", Enabled: true}
	u3 := &domain.User{Email: "u3@example.com", UUID: "33333333-3333-4333-8333-333333333333", SubToken: "tok-u3-123456", Enabled: true}
	for _, u := range []*domain.User{u1, u2, u3} {
		if err := userRepo.Create(ctx, u); err != nil {
			t.Fatalf("seed user %s failed: %v", u.Email, err)
		}
	}

	_ = ticketRepo.Create(ctx, &domain.Ticket{Code: "AAA111", UserID: u1.ID, RemainingUses: 1, ExpiresAt: time.Now().Add(time.Hour).Unix()})
	_ = trafficLogRepo.RecordTraffic(ctx, u1.ID, u1.Email, 100, 200, "2026-11-12")

	t.Run("missing ids returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/users/batch-delete", bytes.NewReader([]byte(`{}`)))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
		}
	})

	t.Run("batch delete removes selected users, orphans, and logs audit", func(t *testing.T) {
		body, _ := json.Marshal(map[string]interface{}{
			"ids": []uint{u1.ID, u2.ID},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/users/batch-delete", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+adminToken)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
		}

		var resp map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("unmarshal response failed: %v", err)
		}
		if resp["message"] != "成功删除 2 位用户" {
			t.Fatalf("unexpected message: %q", resp["message"])
		}

		remaining, err := userRepo.ListAll(ctx)
		if err != nil {
			t.Fatalf("ListAll failed: %v", err)
		}
		if len(remaining) != 1 || remaining[0].ID != u3.ID {
			t.Fatalf("expected only u3 to remain, got %+v", remaining)
		}

		// Orphans for u1 must be cleaned
		var ticketCount int64
		db.Model(&domain.Ticket{}).Where("user_id = ?", u1.ID).Count(&ticketCount)
		if ticketCount != 0 {
			t.Fatalf("expected 0 orphan tickets for u1, got %d", ticketCount)
		}
		logs, _ := trafficLogRepo.GetHistoryByEmail(ctx, u1.Email, 30)
		if len(logs) != 0 {
			t.Fatalf("expected 0 orphan traffic logs for u1, got %d", len(logs))
		}

		// Recreate user with same email and verify zero inherited traffic history
		recreated := &domain.User{
			Email:    u1.Email,
			UUID:     "44444444-4444-4444-8444-444444444444",
			SubToken: "tok-u1-recreated",
			Enabled:  true,
		}
		if err := userRepo.Create(ctx, recreated); err != nil {
			t.Fatalf("recreate user failed: %v", err)
		}
		recreatedHistory, err := userSvc.GetTrafficHistory(ctx, recreated.ID, 30)
		if err != nil {
			t.Fatalf("GetTrafficHistory for recreated user failed: %v", err)
		}
		if len(recreatedHistory) != 0 {
			t.Fatalf("expected 0 traffic logs for recreated user with same email, got %d", len(recreatedHistory))
		}

		// Audit log recorded with ActionUserDelete
		auditLogs, total, err := auditLogRepo.List(ctx, 0, 10, domain.ActionUserDelete, "", "")
		if err != nil || total == 0 || len(auditLogs) == 0 {
			t.Fatalf("expected audit log with ActionUserDelete, got total=%d err=%v", total, err)
		}
	})
}

func TestUserHandler_OnlineIPsSpeedsAndUnsuspend(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "UserHandler-IP-Pass-2026!")

	db, err := repository.InitSQLite(":memory:")
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { _ = sqlDB.Close() })

	userRepo := repository.NewUserRepository(db)
	inboundRepo := repository.NewInboundRepository(db)
	settingRepo := repository.NewSettingRepository(db)
	auditLogRepo := repository.NewGormAuditLogRepository(db)
	auditSvc := service.NewAuditLogService(auditLogRepo)

	ctx := context.Background()
	until := time.Now().Add(15 * time.Minute).UnixMilli()
	u1 := &domain.User{
		Email:          "online@example.com",
		UUID:           "88888888-8888-4888-8888-888888888881",
		SubToken:       "tok-online-1",
		IPLimit:        2,
		Enabled:        true,
		SuspendedUntil: until,
	}
	u2 := &domain.User{
		Email:    "offline@example.com",
		UUID:     "88888888-8888-4888-8888-888888888882",
		SubToken: "tok-offline-2",
		Enabled:  true,
	}
	if err := userRepo.Create(ctx, u1); err != nil {
		t.Fatalf("create u1 failed: %v", err)
	}
	if err := userRepo.Create(ctx, u2); err != nil {
		t.Fatalf("create u2 failed: %v", err)
	}

	tracker := domain.NewUserOnlineIPTracker()
	tracker.UpdateNodeSnapshot(0, map[string][]string{
		"online@example.com": {"203.0.113.10", "198.51.100.2"},
	}, domain.MasterOnlineIPTTL)

	ipLimitSvc := service.NewIPLimitService(tracker, userRepo, settingRepo, nil, nil, nil, nil, auditSvc)
	userSvc := service.NewUserService(userRepo, inboundRepo, nil, nil, nil).WithOnlineIPProvider(ipLimitSvc)
	subSvc := service.NewSubService(userRepo, inboundRepo, settingRepo)

	const jwtSecret = "user-ip-limit-secret"
	router := deliveryHTTP.SetupRouter(&deliveryHTTP.Handlers{
		User: deliveryHTTP.NewUserHandler(userSvc, subSvc, auditSvc).WithIPLimitService(ipLimitSvc),
		Sub:  deliveryHTTP.NewSubHandler(subSvc),
	}, jwtSecret, nil)

	token, err := middleware.GenerateToken("admin", jwtSecret, time.Hour)
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	authHeader := "Bearer " + token

	// 1. GET /api/users includes onlineIpCount, non-nil onlineIps ([]), suspendedUntil, and isOnline=true
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.Header.Set("Authorization", authHeader)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/users expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), `"onlineIps":null`) {
		t.Fatalf("onlineIps must never serialize as null: %s", w.Body.String())
	}
	var listed []domain.User
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatalf("unmarshal users failed: %v", err)
	}
	if len(listed) != 2 || listed[0].OnlineIPCount != 2 || !listed[0].IsOnline || listed[0].SuspendedUntil != until {
		t.Fatalf("unexpected listed user runtime fields: %+v", listed)
	}
	if listed[1].OnlineIPCount != 0 || listed[1].OnlineIPs == nil || len(listed[1].OnlineIPs) != 0 {
		t.Fatalf("expected offline user to have non-nil empty onlineIps, got %+v", listed[1])
	}

	// 2. GET /api/users/speeds enriches onlineIpCount, onlineIps, suspendedUntil, isOnline=true
	req = httptest.NewRequest(http.MethodGet, "/api/users/speeds", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/users/speeds expected 200, got %d", w.Code)
	}
	var speeds map[string]domain.UserSpeedStatus
	if err := json.Unmarshal(w.Body.Bytes(), &speeds); err != nil {
		t.Fatalf("unmarshal speeds failed: %v", err)
	}
	st := speeds["online@example.com"]
	if !st.IsOnline || st.OnlineIPCount != 2 || len(st.OnlineIPs) != 2 || st.SuspendedUntil != until {
		t.Fatalf("unexpected enriched speed status: %+v", st)
	}

	// 3. POST /api/users/:id/unsuspend requires JWT (401 without token)
	req = httptest.NewRequest(http.MethodPost, "/api/users/1/unsuspend", nil)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", w.Code)
	}

	// 4. POST /api/users/999/unsuspend -> 404
	req = httptest.NewRequest(http.MethodPost, "/api/users/999/unsuspend", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown user id, got %d", w.Code)
	}

	// 5. POST /api/users/1/unsuspend -> 200 { message, user }, clears suspendedUntil, logs ip_limit_unsuspend
	req = httptest.NewRequest(http.MethodPost, "/api/users/1/unsuspend", nil)
	req.Header.Set("Authorization", authHeader)
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on unsuspend, got %d: %s", w.Code, w.Body.String())
	}
	var unsuspendResp struct {
		Message string      `json:"message"`
		User    domain.User `json:"user"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &unsuspendResp); err != nil {
		t.Fatalf("unmarshal unsuspend response failed: %v", err)
	}
	if unsuspendResp.Message == "" || unsuspendResp.User.SuspendedUntil != 0 || unsuspendResp.User.OnlineIPs == nil {
		t.Fatalf("unexpected unsuspend response: %+v", unsuspendResp)
	}

	auditLogs, total, err := auditLogRepo.List(ctx, 0, 10, domain.ActionIPLimitUnsuspend, "", "")
	if err != nil || total != 1 || len(auditLogs) != 1 || auditLogs[0].Target != "online@example.com" {
		t.Fatalf("expected 1 ip_limit_unsuspend audit log, got total=%d logs=%+v err=%v", total, auditLogs, err)
	}

	// 6. Negative and zero IDs must be rejected with 400 INVALID_INPUT (prevents uint wraparound)
	for _, badID := range []string{"-1", "0", "1abc"} {
		for _, ep := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPut, "/api/users/" + badID, `{}`},
			{http.MethodDelete, "/api/users/" + badID, ""},
			{http.MethodPost, "/api/users/" + badID + "/reset-traffic", ""},
			{http.MethodPost, "/api/users/" + badID + "/reset-token", ""},
			{http.MethodGet, "/api/users/" + badID + "/share", ""},
			{http.MethodGet, "/api/users/" + badID + "/traffic-history", ""},
		} {
			var bodyReader *bytes.Reader
			if ep.body != "" {
				bodyReader = bytes.NewReader([]byte(ep.body))
			} else {
				bodyReader = bytes.NewReader(nil)
			}
			req = httptest.NewRequest(ep.method, ep.path, bodyReader)
			req.Header.Set("Authorization", authHeader)
			if ep.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			w = httptest.NewRecorder()
			router.ServeHTTP(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400 for %s %s, got %d: %s", ep.method, ep.path, w.Code, w.Body.String())
			}
			var errResp map[string]string
			_ = json.Unmarshal(w.Body.Bytes(), &errResp)
			if errResp["code"] != deliveryHTTP.ErrCodeInvalidInput {
				t.Fatalf("expected code INVALID_INPUT for %s %s, got %+v", ep.method, ep.path, errResp)
			}
		}
	}
}
