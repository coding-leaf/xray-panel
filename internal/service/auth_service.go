package service

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"panel/internal/domain"
	paneljwt "panel/internal/pkg/jwt"
	"panel/internal/pkg/totp"

	"golang.org/x/crypto/bcrypt"
)

const (
	adminJWTTTL   = 7 * 24 * time.Hour
	pending2FATTL = 10 * time.Minute
)

var (
	ErrInvalidCredentials   = errors.New("invalid username or password")
	ErrRequire2FA           = errors.New("invalid 2fa passcode")
	ErrUserNotFound         = errors.New("user not found")
	ErrIncorrectPassword    = errors.New("incorrect password")
	ErrIncorrectOldPassword = errors.New("incorrect old password")
	ErrInvalid2FACode       = errors.New("invalid 2fa verification code")
	Err2FANotEnabled        = errors.New("2fa is not enabled")
	ErrTokenRevoked         = errors.New("token has been revoked")
	Err2FAAlreadyEnabled    = errors.New("2fa is already enabled")
	Err2FASetupExpired       = errors.New("2fa setup session expired or not initiated, please restart setup")
	ErrInvalid2FASecret      = errors.New("invalid 2fa setup secret")
	ErrInvalidPasswordLength = fmt.Errorf("%w: new password must be between 8 and 72 characters", domain.ErrInvalidInput)
)

type LoginResult struct {
	Token       string `json:"token"`
	Username    string `json:"username"`
	TOTPEnabled bool   `json:"totpEnabled"`
}

type pendingTOTP struct {
	secret    string
	expiresAt time.Time
}

type AuthService struct {
	adminRepo domain.AdminRepository
	jwtSecret string
	auditSvc  *AuditLogService

	initPassMu          sync.RWMutex
	initialPasswordFile string

	versionMu    sync.RWMutex
	versionCache map[string]int64
	versionEpoch uint64

	totpMu sync.Mutex

	pending2FAMu sync.Mutex
	pending2FA   map[string]pendingTOTP
}

func NewAuthService(adminRepo domain.AdminRepository, jwtSecret string, auditSvc ...*AuditLogService) *AuthService {
	s := &AuthService{
		adminRepo:    adminRepo,
		jwtSecret:    jwtSecret,
		versionCache: make(map[string]int64),
		pending2FA:   make(map[string]pendingTOTP),
	}
	if len(auditSvc) > 0 {
		s.auditSvc = auditSvc[0]
	}
	return s
}

// SetInitialPasswordFile configures the optional initial-password file path to clean up on password change.
func (s *AuthService) SetInitialPasswordFile(path string) {
	s.initPassMu.Lock()
	s.initialPasswordFile = strings.TrimSpace(path)
	s.initPassMu.Unlock()
}

func (s *AuthService) setCachedTokenVersion(username string, version int64) {
	s.versionMu.Lock()
	s.versionEpoch++
	if s.versionCache == nil {
		s.versionCache = make(map[string]int64)
	}
	s.versionCache[username] = version
	s.versionMu.Unlock()
}

// ValidateTokenVersion verifies that the token's tokenVersion matches the active admin version, failing closed.
func (s *AuthService) ValidateTokenVersion(ctx context.Context, username string, tokenVersion int64) error {
	if s == nil || s.adminRepo == nil || username == "" {
		return ErrTokenRevoked
	}

	s.versionMu.RLock()
	if cachedVersion, ok := s.versionCache[username]; ok {
		s.versionMu.RUnlock()
		if cachedVersion != tokenVersion {
			return ErrTokenRevoked
		}
		return nil
	}
	epoch := s.versionEpoch
	s.versionMu.RUnlock()

	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return ErrTokenRevoked
	}

	s.versionMu.Lock()
	if cachedVersion, ok := s.versionCache[username]; ok {
		s.versionMu.Unlock()
		if cachedVersion != tokenVersion {
			return ErrTokenRevoked
		}
		return nil
	}
	if s.versionEpoch == epoch {
		if s.versionCache == nil {
			s.versionCache = make(map[string]int64)
		}
		s.versionCache[username] = admin.TokenVersion
	}
	s.versionMu.Unlock()

	if admin.TokenVersion != tokenVersion {
		return ErrTokenRevoked
	}
	return nil
}

func (s *AuthService) Login(ctx context.Context, username, password, passcode, clientIP string) (*LoginResult, error) {
	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		if s.auditSvc != nil {
			_ = s.auditSvc.Record(ctx, username, clientIP, domain.ActionAuthLoginFailed, username, "登录失败: 用户名不存在", "FAILED")
		}
		return nil, ErrInvalidCredentials
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)); err != nil {
		if s.auditSvc != nil {
			_ = s.auditSvc.Record(ctx, username, clientIP, domain.ActionAuthLoginFailed, username, "登录失败: 密码错误", "FAILED")
		}
		return nil, ErrInvalidCredentials
	}

	if admin.TOTPEnabled {
		if passcode == "" {
			if s.auditSvc != nil {
				_ = s.auditSvc.Record(ctx, username, clientIP, domain.ActionAuthLoginFailed, username, "登录失败: 2FA 动态码错误", "FAILED")
			}
			return nil, ErrRequire2FA
		}

		s.totpMu.Lock()
		latestAdmin, err := s.adminRepo.GetByUsername(ctx, username)
		if err != nil {
			s.totpMu.Unlock()
			return nil, ErrInvalidCredentials
		}
		admin = latestAdmin

		if admin.TOTPEnabled {
			matchedStep, ok := totp.ValidateWithStep(passcode, admin.TOTPSecret)
			if !ok || matchedStep <= admin.LastTOTPStep {
				s.totpMu.Unlock()
				if s.auditSvc != nil {
					_ = s.auditSvc.Record(ctx, username, clientIP, domain.ActionAuthLoginFailed, username, "登录失败: 2FA 动态码错误", "FAILED")
				}
				return nil, ErrInvalid2FACode
			}

			admin.LastTOTPStep = matchedStep
			admin.UpdatedAt = time.Now()
			if err := s.adminRepo.Update(ctx, admin); err != nil {
				s.totpMu.Unlock()
				return nil, err
			}
		}
		s.totpMu.Unlock()
	}

	s.setCachedTokenVersion(admin.Username, admin.TokenVersion)
	token, err := paneljwt.GenerateTokenWithVersion(admin.Username, admin.TokenVersion, s.jwtSecret, adminJWTTTL)
	if err != nil {
		return nil, err
	}

	if s.auditSvc != nil {
		_ = s.auditSvc.Record(ctx, admin.Username, clientIP, domain.ActionAuthLogin, admin.Username, "管理员登录成功", "SUCCESS")
	}

	return &LoginResult{
		Token:       token,
		Username:    admin.Username,
		TOTPEnabled: admin.TOTPEnabled,
	}, nil
}

func (s *AuthService) ChangePassword(ctx context.Context, username, oldPassword, newPassword, clientIP string) (string, error) {
	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return "", ErrUserNotFound
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(oldPassword)); err != nil {
		return "", ErrIncorrectOldPassword
	}

	if len(newPassword) < 8 || len(newPassword) > 72 {
		return "", ErrInvalidPasswordLength
	}

	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}

	admin.PasswordHash = string(newHash)
	admin.TokenVersion++
	admin.UpdatedAt = time.Now()
	if err := s.adminRepo.Update(ctx, admin); err != nil {
		return "", err
	}

	s.setCachedTokenVersion(admin.Username, admin.TokenVersion)
	s.removeInitialPasswordFile()

	token, err := paneljwt.GenerateTokenWithVersion(admin.Username, admin.TokenVersion, s.jwtSecret, adminJWTTTL)
	if err != nil {
		return "", err
	}

	if s.auditSvc != nil {
		_ = s.auditSvc.Record(ctx, admin.Username, clientIP, domain.ActionAuthPassword, admin.Username, "修改管理员登录密码", "SUCCESS")
	}

	return token, nil
}

func (s *AuthService) removeInitialPasswordFile() {
	s.initPassMu.RLock()
	path := s.initialPasswordFile
	s.initPassMu.RUnlock()

	if path == "" {
		return
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("Failed to remove initial password file", slog.String("path", path), slog.String("error", err.Error()))
	}
}

func (s *AuthService) GetAdminInfo(ctx context.Context, username string) (*domain.AdminUser, error) {
	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return nil, ErrUserNotFound
	}
	return admin, nil
}

func (s *AuthService) Setup2FA(ctx context.Context, username string) (string, string, error) {
	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return "", "", ErrUserNotFound
	}
	if admin.TOTPEnabled {
		return "", "", Err2FAAlreadyEnabled
	}

	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      "XrayPanel",
		AccountName: username,
	})
	if err != nil {
		return "", "", err
	}

	now := time.Now()
	s.pending2FAMu.Lock()
	if s.pending2FA == nil {
		s.pending2FA = make(map[string]pendingTOTP)
	}
	for user, entry := range s.pending2FA {
		if now.After(entry.expiresAt) {
			delete(s.pending2FA, user)
		}
	}
	s.pending2FA[username] = pendingTOTP{
		secret:    key.Secret(),
		expiresAt: now.Add(pending2FATTL),
	}
	s.pending2FAMu.Unlock()

	return key.Secret(), key.URL(), nil
}

func (s *AuthService) Enable2FA(ctx context.Context, username, clientSecret, passcode, clientIP string) (string, error) {
	s.totpMu.Lock()
	defer s.totpMu.Unlock()

	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return "", ErrUserNotFound
	}
	if admin.TOTPEnabled {
		return "", Err2FAAlreadyEnabled
	}

	now := time.Now()
	s.pending2FAMu.Lock()
	for user, entry := range s.pending2FA {
		if now.After(entry.expiresAt) {
			delete(s.pending2FA, user)
		}
	}
	pending, ok := s.pending2FA[username]
	s.pending2FAMu.Unlock()

	if !ok || now.After(pending.expiresAt) {
		return "", Err2FASetupExpired
	}

	if trimmed := strings.TrimSpace(clientSecret); trimmed != "" {
		if subtle.ConstantTimeCompare([]byte(trimmed), []byte(pending.secret)) != 1 {
			return "", ErrInvalid2FASecret
		}
	}

	matchedStep, ok := totp.ValidateWithStep(passcode, pending.secret)
	if !ok {
		return "", ErrInvalid2FACode
	}

	admin.TOTPSecret = pending.secret
	admin.TOTPEnabled = true
	admin.LastTOTPStep = matchedStep
	admin.TokenVersion++
	admin.UpdatedAt = now
	if err := s.adminRepo.Update(ctx, admin); err != nil {
		return "", err
	}

	s.setCachedTokenVersion(admin.Username, admin.TokenVersion)

	s.pending2FAMu.Lock()
	if current, exists := s.pending2FA[username]; exists && current.secret == pending.secret {
		delete(s.pending2FA, username)
	}
	s.pending2FAMu.Unlock()

	token, err := paneljwt.GenerateTokenWithVersion(admin.Username, admin.TokenVersion, s.jwtSecret, adminJWTTTL)
	if err != nil {
		return "", err
	}

	if s.auditSvc != nil {
		_ = s.auditSvc.Record(ctx, admin.Username, clientIP, domain.ActionAuth2FAEnable, admin.Username, "启用二次验证 (2FA)", "SUCCESS")
	}

	return token, nil
}

func (s *AuthService) Disable2FA(ctx context.Context, username, password, passcode, clientIP string) (string, error) {
	admin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		return "", ErrUserNotFound
	}

	if err := bcrypt.CompareHashAndPassword([]byte(admin.PasswordHash), []byte(password)); err != nil {
		return "", ErrIncorrectPassword
	}

	s.totpMu.Lock()
	latestAdmin, err := s.adminRepo.GetByUsername(ctx, username)
	if err != nil {
		s.totpMu.Unlock()
		return "", ErrUserNotFound
	}
	admin = latestAdmin

	if !admin.TOTPEnabled {
		s.totpMu.Unlock()
		return "", Err2FANotEnabled
	}

	if admin.TOTPSecret == "" {
		s.totpMu.Unlock()
		return "", ErrInvalid2FACode
	}

	matchedStep, ok := totp.ValidateWithStep(passcode, admin.TOTPSecret)
	if !ok || matchedStep <= admin.LastTOTPStep {
		s.totpMu.Unlock()
		return "", ErrInvalid2FACode
	}

	admin.TOTPEnabled = false
	admin.TOTPSecret = ""
	admin.LastTOTPStep = 0
	admin.TokenVersion++
	admin.UpdatedAt = time.Now()
	if err := s.adminRepo.Update(ctx, admin); err != nil {
		s.totpMu.Unlock()
		return "", err
	}
	s.totpMu.Unlock()

	s.setCachedTokenVersion(admin.Username, admin.TokenVersion)

	token, err := paneljwt.GenerateTokenWithVersion(admin.Username, admin.TokenVersion, s.jwtSecret, adminJWTTTL)
	if err != nil {
		return "", err
	}

	if s.auditSvc != nil {
		_ = s.auditSvc.Record(ctx, admin.Username, clientIP, domain.ActionAuth2FADisable, admin.Username, "禁用二次验证 (2FA)", "SUCCESS")
	}

	return token, nil
}
