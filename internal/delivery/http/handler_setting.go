package http

import (
	"net/http"

	"panel/internal/delivery/http/middleware"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type SettingHandler struct {
	settingSvc *service.SettingService
}

func NewSettingHandler(settingSvc *service.SettingService) *SettingHandler {
	return &SettingHandler{
		settingSvc: settingSvc,
	}
}

func (h *SettingHandler) GetSettings(c *gin.Context) {
	settings, err := h.settingSvc.GetAllSettings(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to load settings", err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

func (h *SettingHandler) SaveSettings(c *gin.Context) {
	body, ok := bindJSON[map[string]interface{}](c)
	if !ok {
		return
	}

	if err := h.settingSvc.UpdateSettings(c.Request.Context(), body, middleware.GetRealClientIP(c)); err != nil {
		writeDomainError(c, err, "failed to update settings")
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "settings updated successfully"})
}

func (h *SettingHandler) TestTelegram(c *gin.Context) {
	if err := h.settingSvc.TestTelegram(c.Request.Context()); err != nil {
		writeDomainError(c, err, "failed to send test telegram message")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "测试消息发送成功"})
}
