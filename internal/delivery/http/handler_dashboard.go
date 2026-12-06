package http

import (
	"log/slog"
	"net/http"

	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type DashboardHandler struct {
	monitorSvc   *service.MonitorService
	panelVersion string
	commit       string
	buildTime    string
}

func NewDashboardHandler(monitorSvc *service.MonitorService, panelVersion string, meta ...string) *DashboardHandler {
	h := &DashboardHandler{
		monitorSvc:   monitorSvc,
		panelVersion: panelVersion,
	}
	if len(meta) > 0 {
		h.commit = meta[0]
	}
	if len(meta) > 1 {
		h.buildTime = meta[1]
	}
	return h
}

func (h *DashboardHandler) GetDashboard(c *gin.Context) {
	data, err := h.monitorSvc.GetDashboardData(c.Request.Context())
	if err != nil {
		writeDomainError(c, err, "failed to load dashboard data")
		return
	}
	c.JSON(http.StatusOK, data)
}

func (h *DashboardHandler) GetServiceStatus(c *gin.Context) {
	var active bool
	var subState, ver string
	if h.monitorSvc != nil {
		status, v, err := h.monitorSvc.GetServiceStatus(c.Request.Context())
		if err != nil {
			slog.WarnContext(c.Request.Context(), "failed to query xray service status", slog.Any("error", err))
		}
		active = status.Active
		subState = status.SubState
		ver = v
	}
	c.JSON(http.StatusOK, gin.H{
		"active":       active,
		"subState":     subState,
		"version":      ver,
		"panelVersion": h.panelVersion,
		"commit":       h.commit,
		"buildTime":    h.buildTime,
	})
}
