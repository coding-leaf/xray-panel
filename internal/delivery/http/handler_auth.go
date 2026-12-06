package http

import (
	"context"
	"errors"
	"net/http"

	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authSvc *service.AuthService
}

func NewAuthHandler(authSvc *service.AuthService) *AuthHandler {
	return &AuthHandler{
		authSvc: authSvc,
	}
}

// ValidateTokenVersion delegates JWT tokenVersion validation to AuthService, failing closed when uninitialized.
func (h *AuthHandler) ValidateTokenVersion(ctx context.Context, username string, tokenVersion int64) error {
	if h == nil || h.authSvc == nil {
		return service.ErrTokenRevoked
	}
	return h.authSvc.ValidateTokenVersion(ctx, username, tokenVersion)
}

func getAuthenticatedUsername(c *gin.Context) (string, bool) {
	raw, exists := c.Get("username")
	if !exists {
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "unauthorized")
		return "", false
	}
	username, ok := raw.(string)
	if !ok || username == "" {
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "unauthorized")
		return "", false
	}
	return username, true
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Passcode string `json:"passcode"` // TOTP code if enabled
}

func (h *AuthHandler) Login(c *gin.Context) {
	req, ok := bindJSON[LoginRequest](c)
	if !ok {
		return
	}

	res, err := h.authSvc.Login(c.Request.Context(), req.Username, req.Password, req.Passcode, middleware.GetRealClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrRequire2FA) || errors.Is(err, service.ErrInvalid2FACode) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":      "invalid 2fa passcode",
				"code":       ErrCodeUnauthorized,
				"require2fa": true,
			})
			return
		}
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "invalid username or password")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"token":       res.Token,
		"username":    res.Username,
		"totpEnabled": res.TOTPEnabled,
	})
}

type ChangePasswordRequest struct {
	OldPassword string `json:"oldPassword" binding:"required"`
	NewPassword string `json:"newPassword" binding:"required"`
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	username, ok := getAuthenticatedUsername(c)
	if !ok {
		return
	}
	req, ok := bindJSON[ChangePasswordRequest](c)
	if !ok {
		return
	}

	newToken, err := h.authSvc.ChangePassword(c.Request.Context(), username, req.OldPassword, req.NewPassword, middleware.GetRealClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "user not found")
			return
		}
		if errors.Is(err, service.ErrIncorrectOldPassword) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "incorrect old password")
			return
		}
		if errors.Is(err, service.ErrInvalidPasswordLength) || errors.Is(err, domain.ErrInvalidInput) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
			return
		}
		writeDomainError(c, err, "update password failed")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message": "password updated successfully",
		"token":   newToken,
	})
}

func (h *AuthHandler) GetAdminInfo(c *gin.Context) {
	username, ok := getAuthenticatedUsername(c)
	if !ok {
		return
	}
	admin, err := h.authSvc.GetAdminInfo(c.Request.Context(), username)
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) || errors.Is(err, domain.ErrNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "user not found")
			return
		}
		writeInternalError(c, "failed to get admin info", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"username":    admin.Username,
		"totpEnabled": admin.TOTPEnabled,
	})
}

func (h *AuthHandler) Setup2FA(c *gin.Context) {
	username, ok := getAuthenticatedUsername(c)
	if !ok {
		return
	}
	secret, url, err := h.authSvc.Setup2FA(c.Request.Context(), username)
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "user not found")
			return
		}
		if errors.Is(err, service.Err2FAAlreadyEnabled) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
			return
		}
		writeDomainError(c, err, "failed to generate 2fa key")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"secret":     secret,
		"otpauthUrl": url,
	})
}

type Enable2FARequest struct {
	Secret   string `json:"secret"`
	Passcode string `json:"passcode" binding:"required"`
}

func (h *AuthHandler) Enable2FA(c *gin.Context) {
	username, ok := getAuthenticatedUsername(c)
	if !ok {
		return
	}
	req, ok := bindJSON[Enable2FARequest](c)
	if !ok {
		return
	}

	newToken, err := h.authSvc.Enable2FA(c.Request.Context(), username, req.Secret, req.Passcode, middleware.GetRealClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrInvalid2FACode) ||
			errors.Is(err, service.Err2FAAlreadyEnabled) ||
			errors.Is(err, service.Err2FASetupExpired) ||
			errors.Is(err, service.ErrInvalid2FASecret) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
			return
		}
		if errors.Is(err, service.ErrUserNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "user not found")
			return
		}
		writeDomainError(c, err, "failed to enable 2fa")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "2fa enabled successfully",
		"totpEnabled": true,
		"token":       newToken,
	})
}

type Disable2FARequest struct {
	Password string `json:"password" binding:"required"`
	Passcode string `json:"passcode" binding:"required,len=6"`
}

func (h *AuthHandler) Disable2FA(c *gin.Context) {
	username, ok := getAuthenticatedUsername(c)
	if !ok {
		return
	}
	req, ok := bindJSON[Disable2FARequest](c)
	if !ok {
		return
	}

	newToken, err := h.authSvc.Disable2FA(c.Request.Context(), username, req.Password, req.Passcode, middleware.GetRealClientIP(c))
	if err != nil {
		if errors.Is(err, service.ErrUserNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "user not found")
			return
		}
		if errors.Is(err, service.ErrIncorrectPassword) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "incorrect password")
			return
		}
		if errors.Is(err, service.Err2FANotEnabled) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "2fa is not enabled")
			return
		}
		if errors.Is(err, service.ErrInvalid2FACode) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "invalid 2fa passcode")
			return
		}
		writeDomainError(c, err, "failed to disable 2fa")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":     "2fa disabled successfully",
		"totpEnabled": false,
		"token":       newToken,
	})
}
