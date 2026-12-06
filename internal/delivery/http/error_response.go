package http

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"panel/internal/domain"

	"github.com/gin-gonic/gin"
)

const (
	ErrCodeInvalidInput       = "INVALID_INPUT"
	ErrCodeUnauthorized       = "UNAUTHORIZED"
	ErrCodeForbidden          = "FORBIDDEN"
	ErrCodeNotFound           = "NOT_FOUND"
	ErrCodeConflict           = "CONFLICT"
	ErrCodeRateLimited        = "RATE_LIMITED"
	ErrCodeServiceUnavailable = "SERVICE_UNAVAILABLE"
	ErrCodeInternal           = "INTERNAL_ERROR"
)

func writeJSONError(c *gin.Context, status int, code, msg string) {
	c.JSON(status, gin.H{
		"error": msg,
		"code":  code,
	})
}

func writeInternalError(c *gin.Context, publicMsg string, err error) {
	slog.ErrorContext(c.Request.Context(), publicMsg, slog.Any("error", err))
	writeJSONError(c, http.StatusInternalServerError, ErrCodeInternal, publicMsg)
}

func writeDomainError(c *gin.Context, err error, fallbackPublicMsg string) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, domain.ErrInvalidInput),
		errors.Is(err, domain.ErrInvalidConfig),
		errors.Is(err, domain.ErrBackupInvalid),
		errors.Is(err, domain.ErrBackupTooLarge),
		errors.Is(err, domain.ErrTelegramNotConfigured):
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
	case errors.Is(err, domain.ErrUnauthorized):
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, err.Error())
	case errors.Is(err, domain.ErrForbidden),
		errors.Is(err, domain.ErrUserDisabled):
		writeJSONError(c, http.StatusForbidden, ErrCodeForbidden, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeJSONError(c, http.StatusNotFound, ErrCodeNotFound, err.Error())
	case errors.Is(err, domain.ErrAlreadyExists),
		errors.Is(err, domain.ErrNodeHasInbounds),
		errors.Is(err, domain.ErrBackupInProgress):
		writeJSONError(c, http.StatusConflict, ErrCodeConflict, err.Error())
	case errors.Is(err, domain.ErrIPRateLimited):
		writeJSONError(c, http.StatusTooManyRequests, ErrCodeRateLimited, err.Error())
	case errors.Is(err, domain.ErrXrayUnavailable):
		writeJSONError(c, http.StatusServiceUnavailable, ErrCodeServiceUnavailable, err.Error())
	default:
		writeInternalError(c, fallbackPublicMsg, err)
	}
}

func parseUintString(raw string, allowZero bool) (uint, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, false
	}
	val, err := strconv.ParseUint(trimmed, 10, 64)
	if err != nil || (!allowZero && val == 0) || val > uint64(^uint(0)) {
		return 0, false
	}
	return uint(val), true
}

func parseUintParam(c *gin.Context, param, label string, allowZero bool) (uint, bool) {
	if label == "" {
		label = param
	}
	val, ok := parseUintString(c.Param(param), allowZero)
	if !ok {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, fmt.Sprintf("invalid %s", label))
		return 0, false
	}
	return val, true
}

func parsePositiveUintID(c *gin.Context, param, label string) (uint, bool) {
	return parseUintParam(c, param, label, false)
}

func parseOptionalNodeID(c *gin.Context) (uint, bool) {
	nodeIDStr := strings.TrimSpace(c.Query("nodeId"))
	if nodeIDStr == "" || nodeIDStr == "0" {
		return 0, true
	}
	id, ok := parseUintString(nodeIDStr, false)
	if !ok {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "invalid nodeId")
		return 0, false
	}
	return id, true
}

func bindJSON[T any](c *gin.Context) (T, bool) {
	var req T
	if err := c.ShouldBindJSON(&req); err != nil {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
		return req, false
	}
	return req, true
}
