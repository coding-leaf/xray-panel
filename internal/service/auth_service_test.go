package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"panel/internal/domain"
	paneljwt "panel/internal/pkg/jwt"
	"panel/internal/pkg/totp"

	"golang.org/x/crypto/bcrypt"
)

type mockAdminRepo struct {
	mu     sync.RWMutex
	admins map[string]*domain.AdminUser
}

func newMockAdminRepo() *mockAdminRepo {
	return &mockAdminRepo{admins: make(map[string]*domain.AdminUser)}
}

func (m *mockAdminRepo) GetByUsername(ctx context.Context, username string) (*domain.AdminUser, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if a, ok := m.admins[username]; ok {
		copyAdmin := *a
		return &copyAdmin, nil
	}
	return nil, errors.New("admin not found")
}

func (m *mockAdminRepo) Update(ctx context.Context, admin *domain.AdminUser) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copyAdmin := *admin
	m.admins[admin.Username] = &copyAdmin
	return nil
}

func (m *mockAdminRepo) Create(ctx context.Context, admin *domain.AdminUser) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	copyAdmin := *admin
	m.admins[admin.Username] = &copyAdmin
	return nil
}

func TestAuthService_Login(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.DefaultCost)
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
	}

	authSvc := NewAuthService(repo, "test-secret")

	// 1. Success login without 2FA
	res, err := authSvc.Login(context.Background(), "admin", "correct-password", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("expected login success, got err: %v", err)
	}
	if res.Username != "admin" || res.Token == "" || res.TOTPEnabled {
		t.Errorf("unexpected login result: %+v", res)
	}

	// 2. Failed login with wrong password
	_, err = authSvc.Login(context.Background(), "admin", "wrong-password", "", "127.0.0.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// 3. Failed login with non-existent user
	_, err = authSvc.Login(context.Background(), "ghost", "any", "", "127.0.0.1")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// 4. User with 2FA enabled
	secret := "JBSWY3DPEHPK3PXP"
	repo.admins["admin2fa"] = &domain.AdminUser{
		Username:     "admin2fa",
		PasswordHash: string(hash),
		TOTPEnabled:  true,
		TOTPSecret:   secret,
	}

	// 4a. Missing passcode
	_, err = authSvc.Login(context.Background(), "admin2fa", "correct-password", "", "127.0.0.1")
	if !errors.Is(err, ErrRequire2FA) {
		t.Fatalf("expected ErrRequire2FA, got %v", err)
	}

	// 4b. Valid passcode
	validCode, _ := totp.GenerateCode(secret, time.Now())
	res2fa, err := authSvc.Login(context.Background(), "admin2fa", "correct-password", validCode, "127.0.0.1")
	if err != nil {
		t.Fatalf("expected 2fa login success, got err: %v", err)
	}
	if !res2fa.TOTPEnabled {
		t.Errorf("expected TOTPEnabled to be true")
	}
}

func TestAuthService_ChangePassword(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.DefaultCost)
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
	}

	authSvc := NewAuthService(repo, "test-secret")
	initPassPath := filepath.Join(t.TempDir(), "initial-password.txt")
	if err := os.WriteFile(initPassPath, []byte("old-password\n"), 0600); err != nil {
		t.Fatalf("write init pass file failed: %v", err)
	}
	authSvc.SetInitialPasswordFile(initPassPath)

	loginRes, err := authSvc.Login(context.Background(), "admin", "old-password", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("initial login failed: %v", err)
	}
	oldClaims, err := paneljwt.ParseToken(loginRes.Token, "test-secret")
	if err != nil {
		t.Fatalf("ParseToken old failed: %v", err)
	}

	// 1. Wrong old password
	_, err = authSvc.ChangePassword(context.Background(), "admin", "bad-old", "new-pass", "127.0.0.1")
	if !errors.Is(err, ErrIncorrectOldPassword) {
		t.Fatalf("expected ErrIncorrectOldPassword, got %v", err)
	}

	// 1b. Password length < 8 or > 72 must be rejected cleanly
	if _, err := authSvc.ChangePassword(context.Background(), "admin", "old-password", "short7", "127.0.0.1"); err == nil {
		t.Fatalf("expected error for <8 char newPassword")
	}
	if _, err := authSvc.ChangePassword(context.Background(), "admin", "old-password", strings.Repeat("a", 73), "127.0.0.1"); err == nil || !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for >72 byte newPassword, got %v", err)
	}

	// 2. Correct old password bumps TokenVersion, removes initial-password.txt, returns fresh token
	newToken, err := authSvc.ChangePassword(context.Background(), "admin", "old-password", "new-pass", "127.0.0.1")
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if newToken == "" {
		t.Fatal("expected non-empty replacement token")
	}
	if _, err := os.Stat(initPassPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected initial-password.txt to be removed, stat err=%v", err)
	}

	// Old token must fail ValidateTokenVersion, new token must pass
	if err := authSvc.ValidateTokenVersion(context.Background(), "admin", oldClaims.TokenVersion); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected old token version to be revoked, got %v", err)
	}
	newClaims, err := paneljwt.ParseToken(newToken, "test-secret")
	if err != nil {
		t.Fatalf("ParseToken new failed: %v", err)
	}
	if newClaims.TokenVersion != oldClaims.TokenVersion+1 {
		t.Fatalf("expected TokenVersion %d, got %d", oldClaims.TokenVersion+1, newClaims.TokenVersion)
	}
	if err := authSvc.ValidateTokenVersion(context.Background(), "admin", newClaims.TokenVersion); err != nil {
		t.Fatalf("expected new token version to validate, got %v", err)
	}

	// Verify login with new password issues token with updated version
	loginRes2, err := authSvc.Login(context.Background(), "admin", "new-pass", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("expected login with new password, got err: %v", err)
	}
	login2Claims, _ := paneljwt.ParseToken(loginRes2.Token, "test-secret")
	if login2Claims.TokenVersion != newClaims.TokenVersion {
		t.Fatalf("expected post-change login version %d, got %d", newClaims.TokenVersion, login2Claims.TokenVersion)
	}
}

func TestAuthService_2FALifecycle(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.DefaultCost)
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
	}

	authSvc := NewAuthService(repo, "test-secret")
	loginRes, err := authSvc.Login(context.Background(), "admin", "password123", "", "127.0.0.1")
	if err != nil {
		t.Fatalf("initial login failed: %v", err)
	}
	v0Claims, _ := paneljwt.ParseToken(loginRes.Token, "test-secret")

	// 1. Setup 2FA
	secret, url, err := authSvc.Setup2FA(context.Background(), "admin")
	if err != nil || secret == "" || url == "" {
		t.Fatalf("Setup2FA failed: err=%v, secret=%s, url=%s", err, secret, url)
	}

	// 2. Enable 2FA with invalid code (must keep pending secret for retry)
	_, err = authSvc.Enable2FA(context.Background(), "admin", secret, "000000", "127.0.0.1")
	if !errors.Is(err, ErrInvalid2FACode) {
		t.Fatalf("expected ErrInvalid2FACode, got %v", err)
	}

	// 2b. Mismatched client secret must be rejected
	_, err = authSvc.Enable2FA(context.Background(), "admin", "JBSWY3DPEHPK3PXP", "000000", "127.0.0.1")
	if !errors.Is(err, ErrInvalid2FASecret) {
		t.Fatalf("expected ErrInvalid2FASecret, got %v", err)
	}

	// 3. Enable 2FA with valid code and empty clientSecret (server-side pending secret)
	validCode, _ := totp.GenerateCode(secret, time.Now())
	enableToken, err := authSvc.Enable2FA(context.Background(), "admin", "", validCode, "127.0.0.1")
	if err != nil {
		t.Fatalf("expected Enable2FA success, got %v", err)
	}
	v1Claims, err := paneljwt.ParseToken(enableToken, "test-secret")
	if err != nil || v1Claims.TokenVersion != 1 {
		t.Fatalf("expected tokenVersion 1 after Enable2FA, got %+v err=%v", v1Claims, err)
	}
	if err := authSvc.ValidateTokenVersion(context.Background(), "admin", v0Claims.TokenVersion); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected v0 token revoked after Enable2FA, got %v", err)
	}

	info, err := authSvc.GetAdminInfo(context.Background(), "admin")
	if err != nil || !info.TOTPEnabled {
		t.Fatalf("expected TOTPEnabled to be true, got %+v, err=%v", info, err)
	}

	// 4. Disable 2FA with wrong password
	_, err = authSvc.Disable2FA(context.Background(), "admin", "wrong-pass", validCode, "127.0.0.1")
	if !errors.Is(err, ErrIncorrectPassword) {
		t.Fatalf("expected ErrIncorrectPassword, got %v", err)
	}

	// 4b. Replaying the activation code on Disable2FA in the same step must fail
	_, err = authSvc.Disable2FA(context.Background(), "admin", "password123", validCode, "127.0.0.1")
	if !errors.Is(err, ErrInvalid2FACode) {
		t.Fatalf("expected ErrInvalid2FACode on same-step replay in Disable2FA, got %v", err)
	}

	// 5. Disable 2FA with correct password and next-step valid code (+30s inside +/-1 window)
	validCode2, _ := totp.GenerateCode(secret, time.Now().Add(30*time.Second))
	disableToken, err := authSvc.Disable2FA(context.Background(), "admin", "password123", validCode2, "127.0.0.1")
	if err != nil {
		t.Fatalf("expected Disable2FA success, got %v", err)
	}
	v2Claims, err := paneljwt.ParseToken(disableToken, "test-secret")
	if err != nil || v2Claims.TokenVersion != 2 {
		t.Fatalf("expected tokenVersion 2 after Disable2FA, got %+v err=%v", v2Claims, err)
	}
	if err := authSvc.ValidateTokenVersion(context.Background(), "admin", v1Claims.TokenVersion); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected v1 token revoked after Disable2FA, got %v", err)
	}

	info, _ = authSvc.GetAdminInfo(context.Background(), "admin")
	if info.TOTPEnabled || info.LastTOTPStep != 0 {
		t.Fatalf("expected TOTPEnabled=false and LastTOTPStep=0 after disable, got %+v", info)
	}
}

func TestAuthService_TOTPReplayBlocked(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	secret := "JBSWY3DPEHPK3PXP"
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
		TOTPEnabled:  true,
		TOTPSecret:   secret,
	}

	authSvc := NewAuthService(repo, "test-secret")
	now := time.Now()
	code, err := totp.GenerateCode(secret, now)
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}

	// First login with code succeeds
	if _, err := authSvc.Login(context.Background(), "admin", "password123", code, "127.0.0.1"); err != nil {
		t.Fatalf("first login failed: %v", err)
	}

	// Replaying the same code within the same 90s window must fail
	if _, err := authSvc.Login(context.Background(), "admin", "password123", code, "127.0.0.1"); !errors.Is(err, ErrInvalid2FACode) {
		t.Fatalf("expected ErrInvalid2FACode on replay login, got %v", err)
	}

	// Backward step (T-1) within 90s window must also fail
	pastCode, err := totp.GenerateCode(secret, now.Add(-30*time.Second))
	if err == nil && pastCode != code {
		if _, err := authSvc.Login(context.Background(), "admin", "password123", pastCode, "127.0.0.1"); !errors.Is(err, ErrInvalid2FACode) {
			t.Fatalf("expected ErrInvalid2FACode on backward step replay, got %v", err)
		}
	}

	// Recreated AuthService instance (simulating panel restart) still blocks replay because LastTOTPStep is persisted
	authSvcRestarted := NewAuthService(repo, "test-secret")
	if _, err := authSvcRestarted.Login(context.Background(), "admin", "password123", code, "127.0.0.1"); !errors.Is(err, ErrInvalid2FACode) {
		t.Fatalf("expected ErrInvalid2FACode after AuthService restart, got %v", err)
	}

	// Next step (+30s) succeeds
	nextCode, err := totp.GenerateCode(secret, now.Add(30*time.Second))
	if err != nil {
		t.Fatalf("GenerateCode next failed: %v", err)
	}
	if _, err := authSvcRestarted.Login(context.Background(), "admin", "password123", nextCode, "127.0.0.1"); err != nil {
		t.Fatalf("expected next step login to succeed, got %v", err)
	}
}

func TestAuthService_ConcurrentTOTPReplay(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	secret := "JBSWY3DPEHPK3PXP"
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
		TOTPEnabled:  true,
		TOTPSecret:   secret,
	}

	authSvc := NewAuthService(repo, "test-secret")
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}

	const workers = 12
	var successes atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := authSvc.Login(context.Background(), "admin", "password123", code, "127.0.0.1"); err == nil {
				successes.Add(1)
			}
		}()
	}

	close(start)
	wg.Wait()

	if got := successes.Load(); got != 1 {
		t.Fatalf("expected exactly 1 concurrent TOTP login success, got %d", got)
	}
}

func TestAuthService_2FAOverwriteAndPendingTTL(t *testing.T) {
	repo := newMockAdminRepo()
	hash, _ := bcrypt.GenerateFromPassword([]byte("password123"), bcrypt.MinCost)
	existingSecret := "JBSWY3DPEHPK3PXP"
	repo.admins["admin"] = &domain.AdminUser{
		Username:     "admin",
		PasswordHash: string(hash),
		TOTPEnabled:  true,
		TOTPSecret:   existingSecret,
	}

	authSvc := NewAuthService(repo, "test-secret")

	// Setup2FA must fail if 2FA is already enabled
	if _, _, err := authSvc.Setup2FA(context.Background(), "admin"); !errors.Is(err, Err2FAAlreadyEnabled) {
		t.Fatalf("expected Err2FAAlreadyEnabled on Setup2FA, got %v", err)
	}

	// Enable2FA with attacker-chosen secret must fail when 2FA is already enabled
	attackerSecret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	attackerCode, _ := totp.GenerateCode(attackerSecret, time.Now())
	if _, err := authSvc.Enable2FA(context.Background(), "admin", attackerSecret, attackerCode, "127.0.0.1"); !errors.Is(err, Err2FAAlreadyEnabled) {
		t.Fatalf("expected Err2FAAlreadyEnabled on Enable2FA, got %v", err)
	}

	// Fresh user without Setup2FA must fail with Err2FASetupExpired
	repo.admins["fresh"] = &domain.AdminUser{
		Username:     "fresh",
		PasswordHash: string(hash),
	}
	if _, err := authSvc.Enable2FA(context.Background(), "fresh", attackerSecret, attackerCode, "127.0.0.1"); !errors.Is(err, Err2FASetupExpired) {
		t.Fatalf("expected Err2FASetupExpired without Setup2FA, got %v", err)
	}

	// Expired pending setup must fail with Err2FASetupExpired
	secret, _, err := authSvc.Setup2FA(context.Background(), "fresh")
	if err != nil {
		t.Fatalf("Setup2FA fresh failed: %v", err)
	}
	authSvc.pending2FAMu.Lock()
	entry := authSvc.pending2FA["fresh"]
	entry.expiresAt = time.Now().Add(-time.Minute)
	authSvc.pending2FA["fresh"] = entry
	authSvc.pending2FAMu.Unlock()

	freshCode, _ := totp.GenerateCode(secret, time.Now())
	if _, err := authSvc.Enable2FA(context.Background(), "fresh", "", freshCode, "127.0.0.1"); !errors.Is(err, Err2FASetupExpired) {
		t.Fatalf("expected Err2FASetupExpired for expired pending setup, got %v", err)
	}
}

func TestAuthService_ValidateTokenVersion_FailClosed(t *testing.T) {
	nilRepoSvc := NewAuthService(nil, "test-secret")
	if err := nilRepoSvc.ValidateTokenVersion(context.Background(), "admin", 0); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked when adminRepo is nil, got %v", err)
	}

	repo := newMockAdminRepo()
	svc := NewAuthService(repo, "test-secret")
	if err := svc.ValidateTokenVersion(context.Background(), "missing", 0); !errors.Is(err, ErrTokenRevoked) {
		t.Fatalf("expected ErrTokenRevoked when admin is missing, got %v", err)
	}
}
