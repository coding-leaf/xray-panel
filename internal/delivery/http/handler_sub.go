package http

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type SubHandler struct {
	subSvc *service.SubService
}

func NewSubHandler(subSvc *service.SubService) *SubHandler {
	return &SubHandler{subSvc: subSvc}
}

func (h *SubHandler) GetSubscription(c *gin.Context) {
	token := c.Param("token")
	if token == "" {
		token = c.Query("token")
	}
	if token == "" {
		c.String(http.StatusBadRequest, "token is required")
		return
	}

	tagFilter := c.Query("tag")
	reqHost := c.Request.Host
	format := strings.TrimSpace(c.Query("format"))
	if format == "" {
		format = strings.TrimSpace(c.Query("type"))
	}
	if format == "" {
		format = detectFormatFromUA(c.GetHeader("User-Agent"))
	}

	var routeFilters []uint16
	if rStr := c.Query("route"); rStr != "" {
		if val, err := strconv.ParseUint(rStr, 10, 16); err == nil && val > 0 {
			routeFilters = append(routeFilters, uint16(val))
		}
	}

	payload, output, err := h.subSvc.ExportUserSubscription(c.Request.Context(), token, tagFilter, reqHost, format, routeFilters...)
	if err != nil {
		if errors.Is(err, domain.ErrSubscriptionToken) {
			c.String(http.StatusForbidden, "invalid or missing subscription token")
			return
		}
		if errors.Is(err, domain.ErrUserDisabled) {
			c.String(http.StatusForbidden, "user is disabled")
			return
		}
		if errors.Is(err, domain.ErrQuotaExceeded) {
			c.String(http.StatusForbidden, "subscription quota exceeded or expired")
			return
		}
		slog.ErrorContext(c.Request.Context(), "failed to export subscription", slog.Any("error", err))
		c.String(http.StatusInternalServerError, "subscription temporarily unavailable")
		return
	}

	// 注入 Subscription-Userinfo 标准响应头: upload=X; download=Y; total=Z; expire=E
	var expireSec int64 = 0
	if payload.ExpireTime > 0 {
		expireSec = payload.ExpireTime / 1000
	}
	c.Header("Subscription-Userinfo", fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d", payload.UpBytes, payload.DownBytes, payload.TotalBytes, expireSec))

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "clash", "clash-meta", "mihomo":
		c.Header("Content-Type", "application/yaml; charset=utf-8")
	case "sing-box", "singbox":
		c.Header("Content-Type", "application/json; charset=utf-8")
	default:
		c.Header("Content-Type", "text/plain; charset=utf-8")
	}

	interval := 24
	if payload.UpdateInterval > 0 {
		interval = payload.UpdateInterval
	}
	c.Header("Profile-Update-Interval", strconv.Itoa(interval))
	if payload.ProfileTitle != "" {
		c.Header("Profile-Title", payload.ProfileTitle)
	}
	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0")
	c.Header("Pragma", "no-cache")
	c.Header("Expires", "0")

	// 返回对应格式的订阅内容
	c.String(http.StatusOK, output)
}

func detectFormatFromUA(userAgent string) string {
	ua := strings.ToLower(strings.TrimSpace(userAgent))
	switch {
	case strings.Contains(ua, "clash"), strings.Contains(ua, "mihomo"), strings.Contains(ua, "stash"):
		return "clash"
	case strings.Contains(ua, "sing-box"), strings.Contains(ua, "singbox"):
		return "sing-box"
	default:
		return ""
	}
}
