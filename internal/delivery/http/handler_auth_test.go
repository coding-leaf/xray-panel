package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"panel/internal/adapter/repository"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
	"panel/internal/pkg/totp"
	"golang.org/x/crypto/bcrypt"
)

type mockAdminRepo struct {
	admin *domain.AdminUser
}

func (m *mockAdminRepo) GetByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	if m.admin != nil && m.admin.Username == username {
		return m.admin, nil
	}
	return nil, domain.ErrNotFound
}

func (m *mockAdminRepo) Update(ctx context.Context, admin *domain.AdminUser) error {
	m.admin = admin
	return nil
}

func (m *mockAdminRepo) Create(ctx context.Context, admin *domain.AdminUser) error {
	m.admin = admin
	return nil
}

func TestAuthHandler_Disable2FA(t *testing.T) {
	gin.SetMode(gin.TestMode)

	password := "correct-password"
	pwdHash, _ := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "XrayPanelTest",
		AccountName: "admin",
	})
	if err != nil {
		t.Fatalf("failed to generate totp key: %v", err)
	}
	secret := key.Secret()

	newTestContext := func(admin *domain.AdminUser, reqBody map[string]interface{}) (*AuthHandler, *httptest.ResponseRecorder, *gin.Context) {
		repo := &mockAdminRepo{admin: admin}
		authSvc := service.NewAuthService(repo, "test-secret")
		handler := NewAuthHandler(authSvc)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("username", "admin")

		bodyBytes, _ := json.Marshal(reqBody)
		c.Request = httptest.NewRequest("POST", "/api/auth/2fa/disable", bytes.NewReader(bodyBytes))
		c.Request.Header.Set("Content-Type", "application/json")
		return handler, w, c
	}

	t.Run("Empty passcode must be rejected (SEC-01)", func(t *testing.T) {
		admin := &domain.AdminUser{
			Username:     "admin",
			PasswordHash: string(pwdHash),
			TOTPEnabled:  true,
			TOTPSecret:   secret,
		}
		handler, w, c := newTestContext(admin, map[string]interface{}{
			"password": password,
			"passcode": "",
		})

		handler.Disable2FA(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400 for empty passcode, got %d. Body: %s", w.Code, w.Body.String())
		}
		if !admin.TOTPEnabled {
			t.Fatalf("2FA was disabled despite empty passcode! Vulnerability SEC-01 reproduced!")
		}
	})

	t.Run("Invalid passcode must be rejected", func(t *testing.T) {
		admin := &domain.AdminUser{
			Username:     "admin",
			PasswordHash: string(pwdHash),
			TOTPEnabled:  true,
			TOTPSecret:   secret,
		}
		handler, w, c := newTestContext(admin, map[string]interface{}{
			"password": password,
			"passcode": "000000",
		})

		handler.Disable2FA(c)

		if w.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400 for wrong passcode, got %d. Body: %s", w.Code, w.Body.String())
		}
		if !admin.TOTPEnabled {
			t.Fatalf("2FA was disabled with wrong passcode!")
		}
	})

	t.Run("Valid password and valid passcode must successfully disable 2FA", func(t *testing.T) {
		admin := &domain.AdminUser{
			Username:     "admin",
			PasswordHash: string(pwdHash),
			TOTPEnabled:  true,
			TOTPSecret:   secret,
		}
		validPasscode, err := totp.GenerateCode(secret, time.Now())
		if err != nil {
			t.Fatalf("generate code failed: %v", err)
		}

		handler, w, c := newTestContext(admin, map[string]interface{}{
			"password": password,
			"passcode": validPasscode,
		})

		handler.Disable2FA(c)

		if w.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d. Body: %s", w.Code, w.Body.String())
		}
		if admin.TOTPEnabled {
			t.Fatalf("expected TOTPEnabled to be false, but still true")
		}
		if admin.TOTPSecret != "" {
			t.Fatalf("expected TOTPSecret to be cleared, got %s", admin.TOTPSecret)
		}
	})
}

func TestAuthHandler_Enable2FA_ServerSidePendingSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pwdHash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	admin := &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(pwdHash),
	}
	repo := &mockAdminRepo{admin: admin}
	authSvc := service.NewAuthService(repo, "test-secret")
	handler := NewAuthHandler(authSvc)

	// Setup2FA issues server-side secret
	wSetup := httptest.NewRecorder()
	cSetup, _ := gin.CreateTestContext(wSetup)
	cSetup.Set("username", "admin")
	cSetup.Request = httptest.NewRequest("GET", "/api/auth/2fa/setup", nil)
	handler.Setup2FA(cSetup)
	if wSetup.Code != http.StatusOK {
		t.Fatalf("Setup2FA failed: %d %s", wSetup.Code, wSetup.Body.String())
	}
	var setupRes struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(wSetup.Body.Bytes(), &setupRes)

	// Enable2FA with ONLY {passcode} (no secret) must succeed
	code, err := totp.GenerateCode(setupRes.Secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}
	bodyBytes, _ := json.Marshal(map[string]interface{}{
		"passcode": code,
	})
	wEnable := httptest.NewRecorder()
	cEnable, _ := gin.CreateTestContext(wEnable)
	cEnable.Set("username", "admin")
	cEnable.Request = httptest.NewRequest("POST", "/api/auth/2fa/enable", bytes.NewReader(bodyBytes))
	cEnable.Request.Header.Set("Content-Type", "application/json")
	handler.Enable2FA(cEnable)

	if wEnable.Code != http.StatusOK {
		t.Fatalf("expected 200 OK when enabling 2FA with passcode only, got %d: %s", wEnable.Code, wEnable.Body.String())
	}
	var enableRes map[string]interface{}
	_ = json.Unmarshal(wEnable.Body.Bytes(), &enableRes)
	if tok, _ := enableRes["token"].(string); tok == "" {
		t.Fatalf("expected fresh token in Enable2FA response, got %v", enableRes)
	}

	// Setup2FA and Enable2FA must return 400 when 2FA is already enabled
	wSetupAgain := httptest.NewRecorder()
	cSetupAgain, _ := gin.CreateTestContext(wSetupAgain)
	cSetupAgain.Set("username", "admin")
	cSetupAgain.Request = httptest.NewRequest("GET", "/api/auth/2fa/setup", nil)
	handler.Setup2FA(cSetupAgain)
	if wSetupAgain.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on Setup2FA when already enabled, got %d: %s", wSetupAgain.Code, wSetupAgain.Body.String())
	}

	wEnableAgain := httptest.NewRecorder()
	cEnableAgain, _ := gin.CreateTestContext(wEnableAgain)
	cEnableAgain.Set("username", "admin")
	cEnableAgain.Request = httptest.NewRequest("POST", "/api/auth/2fa/enable", bytes.NewReader(bodyBytes))
	cEnableAgain.Request.Header.Set("Content-Type", "application/json")
	handler.Enable2FA(cEnableAgain)
	if wEnableAgain.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on Enable2FA when already enabled, got %d: %s", wEnableAgain.Code, wEnableAgain.Body.String())
	}
}

func TestAuthHandler_ChangePasswordAndValidateTokenVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pwdHash, _ := bcrypt.GenerateFromPassword([]byte("old-pass"), bcrypt.MinCost)
	admin := &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(pwdHash),
	}
	repo := &mockAdminRepo{admin: admin}
	authSvc := service.NewAuthService(repo, "test-secret")
	handler := NewAuthHandler(authSvc)

	if err := handler.ValidateTokenVersion(context.Background(), "admin", 0); err != nil {
		t.Fatalf("expected version 0 to validate, got %v", err)
	}

	bodyBytes, _ := json.Marshal(map[string]string{
		"oldPassword": "old-pass",
		"newPassword": "new-pass-123",
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("username", "admin")
	c.Request = httptest.NewRequest("POST", "/api/auth/change-password", bytes.NewReader(bodyBytes))
	c.Request.Header.Set("Content-Type", "application/json")
	handler.ChangePassword(c)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}
	var res map[string]interface{}
	_ = json.Unmarshal(w.Body.Bytes(), &res)
	if tok, _ := res["token"].(string); tok == "" {
		t.Fatalf("expected fresh token in ChangePassword response, got %v", res)
	}

	if err := handler.ValidateTokenVersion(context.Background(), "admin", 0); err == nil {
		t.Fatalf("expected version 0 to fail after ChangePassword")
	}
	if err := handler.ValidateTokenVersion(context.Background(), "admin", 1); err != nil {
		t.Fatalf("expected version 1 to validate after ChangePassword, got %v", err)
	}

	var nilHandler *AuthHandler
	if err := nilHandler.ValidateTokenVersion(context.Background(), "admin", 0); err == nil {
		t.Fatalf("expected nil AuthHandler.ValidateTokenVersion to fail closed")
	}

	// Password length validation (<8 or >72 bytes must return 400 Bad Request)
	for _, badPwd := range []string{"1234567", strings.Repeat("p", 73)} {
		badBody, _ := json.Marshal(map[string]string{
			"oldPassword": "new-pass-123",
			"newPassword": badPwd,
		})
		bw := httptest.NewRecorder()
		bc, _ := gin.CreateTestContext(bw)
		bc.Set("username", "admin")
		bc.Request = httptest.NewRequest("POST", "/api/auth/change-password", bytes.NewReader(badBody))
		bc.Request.Header.Set("Content-Type", "application/json")
		handler.ChangePassword(bc)
		if bw.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 Bad Request for invalid newPassword length (%d bytes), got %d: %s", len(badPwd), bw.Code, bw.Body.String())
		}
	}
}

func TestAuthRouter_TokenRevocationAndInitialPasswordCleanup(t *testing.T) {
	t.Setenv("PANEL_INIT_PASSWORD", "")

	dbPath := filepath.Join(t.TempDir(), "panel.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db.DB() failed: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	passFile := repository.InitialPasswordFilePath(dbPath)
	rawPass, err := os.ReadFile(passFile)
	if err != nil {
		t.Fatalf("expected initial-password.txt to exist: %v", err)
	}
	initPassword := strings.TrimSpace(string(rawPass))
	if initPassword == "" {
		t.Fatal("expected non-empty generated initial password")
	}

	const jwtSecret = "router-revocation-test-secret"
	adminRepo := repository.NewAdminRepository(db)
	authSvc := service.NewAuthService(adminRepo, jwtSecret)
	authSvc.SetInitialPasswordFile(passFile)

	router := SetupRouter(&Handlers{
		Auth: NewAuthHandler(authSvc),
	}, jwtSecret, nil)

	doJSON := func(method, path, token string, body interface{}) *httptest.ResponseRecorder {
		var bodyReader *bytes.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			bodyReader = bytes.NewReader(b)
		} else {
			bodyReader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, bodyReader)
		req.RemoteAddr = "127.0.0.1:41000"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	// 1. Login with generated initial password -> token0
	wLogin := doJSON(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin",
		"password": initPassword,
	})
	if wLogin.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", wLogin.Code, wLogin.Body.String())
	}
	var loginRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wLogin.Body.Bytes(), &loginRes)
	token0 := loginRes.Token
	if token0 == "" {
		t.Fatal("expected non-empty initial token")
	}

	if wInfo := doJSON(http.MethodGet, "/api/auth/info", token0, nil); wInfo.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/auth/info with token0, got %d: %s", wInfo.Code, wInfo.Body.String())
	}

	// 2. ChangePassword via router revokes token0, returns token1, and deletes initial-password.txt
	const newPassword = "NewStrongPassword!2026"
	wPwd := doJSON(http.MethodPost, "/api/auth/change-password", token0, map[string]string{
		"oldPassword": initPassword,
		"newPassword": newPassword,
	})
	if wPwd.Code != http.StatusOK {
		t.Fatalf("change-password failed: %d %s", wPwd.Code, wPwd.Body.String())
	}
	var pwdRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wPwd.Body.Bytes(), &pwdRes)
	token1 := pwdRes.Token
	if token1 == "" || token1 == token0 {
		t.Fatalf("expected fresh replacement token1, got %q", token1)
	}
	if _, err := os.Stat(passFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected initial-password.txt deleted after change-password, stat err=%v", err)
	}
	if wOld := doJSON(http.MethodGet, "/api/auth/info", token0, nil); wOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked token0 after change-password, got %d: %s", wOld.Code, wOld.Body.String())
	}
	if wNew := doJSON(http.MethodGet, "/api/auth/info", token1, nil); wNew.Code != http.StatusOK {
		t.Fatalf("expected 200 for fresh token1 after change-password, got %d: %s", wNew.Code, wNew.Body.String())
	}

	// 3. Setup2FA + Enable2FA via router revokes token1 and returns token2
	wSetup := doJSON(http.MethodGet, "/api/auth/2fa/setup", token1, nil)
	if wSetup.Code != http.StatusOK {
		t.Fatalf("2fa/setup failed: %d %s", wSetup.Code, wSetup.Body.String())
	}
	var setupRes struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(wSetup.Body.Bytes(), &setupRes)
	codeEnable, err := totp.GenerateCode(setupRes.Secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateCode enable failed: %v", err)
	}

	wEnable := doJSON(http.MethodPost, "/api/auth/2fa/enable", token1, map[string]string{
		"passcode": codeEnable,
	})
	if wEnable.Code != http.StatusOK {
		t.Fatalf("2fa/enable failed: %d %s", wEnable.Code, wEnable.Body.String())
	}
	var enableRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wEnable.Body.Bytes(), &enableRes)
	token2 := enableRes.Token
	if token2 == "" || token2 == token1 {
		t.Fatalf("expected fresh replacement token2, got %q", token2)
	}
	if wOld := doJSON(http.MethodGet, "/api/auth/info", token1, nil); wOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked token1 after 2fa/enable, got %d: %s", wOld.Code, wOld.Body.String())
	}
	if wNew := doJSON(http.MethodGet, "/api/auth/info", token2, nil); wNew.Code != http.StatusOK {
		t.Fatalf("expected 200 for fresh token2 after 2fa/enable, got %d: %s", wNew.Code, wNew.Body.String())
	}

	// 4. Disable2FA via router revokes token2 and returns token3
	codeDisable, err := totp.GenerateCode(setupRes.Secret, time.Now().Add(30*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode disable failed: %v", err)
	}
	wDisable := doJSON(http.MethodPost, "/api/auth/2fa/disable", token2, map[string]string{
		"password": newPassword,
		"passcode": codeDisable,
	})
	if wDisable.Code != http.StatusOK {
		t.Fatalf("2fa/disable failed: %d %s", wDisable.Code, wDisable.Body.String())
	}
	var disableRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(wDisable.Body.Bytes(), &disableRes)
	token3 := disableRes.Token
	if token3 == "" || token3 == token2 {
		t.Fatalf("expected fresh replacement token3, got %q", token3)
	}
	if wOld := doJSON(http.MethodGet, "/api/auth/info", token2, nil); wOld.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked token2 after 2fa/disable, got %d: %s", wOld.Code, wOld.Body.String())
	}
	if wNew := doJSON(http.MethodGet, "/api/auth/info", token3, nil); wNew.Code != http.StatusOK {
		t.Fatalf("expected 200 for fresh token3 after 2fa/disable, got %d: %s", wNew.Code, wNew.Body.String())
	}
}

func TestAuthHandler_AuditIPUsesRealClientIP(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "audit_ip.db")
	db, err := repository.InitSQLite(dbPath)
	if err != nil {
		t.Fatalf("InitSQLite failed: %v", err)
	}
	if sqlDB, err := db.DB(); err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}

	adminRepo := repository.NewAdminRepository(db)
	auditRepo := repository.NewGormAuditLogRepository(db)
	auditSvc := service.NewAuditLogService(auditRepo)
	pwdHash, _ := bcrypt.GenerateFromPassword([]byte("admin-pass-123"), bcrypt.MinCost)
	if err := adminRepo.Update(context.Background(), &domain.AdminUser{
		ID:           1,
		Username:     "admin",
		PasswordHash: string(pwdHash),
	}); err != nil {
		t.Fatalf("seed admin password failed: %v", err)
	}

	authSvc := service.NewAuthService(adminRepo, "audit-ip-secret", auditSvc)
	router := SetupRouter(&Handlers{
		Auth:     NewAuthHandler(authSvc),
		AuditLog: NewAuditLogHandler(auditSvc),
	}, "audit-ip-secret", nil)

	body, _ := json.Marshal(map[string]string{
		"username": "admin",
		"password": "admin-pass-123",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = "127.0.0.1:43210"
	req.Header.Set("X-Real-IP", "198.51.100.77")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d: %s", w.Code, w.Body.String())
	}

	logs, _, err := auditSvc.List(context.Background(), 1, 10, domain.ActionAuthLogin, "", "")
	if err != nil || len(logs) == 0 {
		t.Fatalf("expected login audit log, got len=%d err=%v", len(logs), err)
	}
	if logs[0].IP != "198.51.100.77" {
		t.Fatalf("expected audit log IP to use GetRealClientIP '198.51.100.77', got %q", logs[0].IP)
	}
}

func TestAuthHandler_MissingOrInvalidUsernameReturns401(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &mockAdminRepo{}
	authSvc := service.NewAuthService(repo, "test-secret")
	handler := NewAuthHandler(authSvc)

	type endpoint struct {
		name   string
		method string
		path   string
		fn     func(*gin.Context)
	}

	endpoints := []endpoint{
		{name: "ChangePassword", method: http.MethodPost, path: "/api/auth/change-password", fn: handler.ChangePassword},
		{name: "GetAdminInfo", method: http.MethodGet, path: "/api/auth/info", fn: handler.GetAdminInfo},
		{name: "Setup2FA", method: http.MethodGet, path: "/api/auth/2fa/setup", fn: handler.Setup2FA},
		{name: "Enable2FA", method: http.MethodPost, path: "/api/auth/2fa/enable", fn: handler.Enable2FA},
		{name: "Disable2FA", method: http.MethodPost, path: "/api/auth/2fa/disable", fn: handler.Disable2FA},
	}

	cases := []struct {
		name  string
		setup func(*gin.Context)
	}{
		{name: "missing", setup: func(c *gin.Context) {}},
		{name: "non-string", setup: func(c *gin.Context) { c.Set("username", 12345) }},
		{name: "empty-string", setup: func(c *gin.Context) { c.Set("username", "") }},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				tc.setup(c)
				c.Request = httptest.NewRequest(ep.method, ep.path, bytes.NewReader([]byte(`{}`)))
				c.Request.Header.Set("Content-Type", "application/json")

				ep.fn(c)

				if w.Code != http.StatusUnauthorized {
					t.Fatalf("expected 401 Unauthorized for %s (%s), got %d: %s", ep.name, tc.name, w.Code, w.Body.String())
				}
				var errBody map[string]string
				if err := json.Unmarshal(w.Body.Bytes(), &errBody); err != nil || errBody["code"] != ErrCodeUnauthorized {
					t.Fatalf("expected code UNAUTHORIZED for %s (%s), got %s", ep.name, tc.name, w.Body.String())
				}
			})
		}
	}
}


