package http

import (
	"net/http"

	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type RoutingHandler struct {
	configSvc *service.ConfigService
	auditSvc  *service.AuditLogService
}

func NewRoutingHandler(configSvc *service.ConfigService, auditSvc ...*service.AuditLogService) *RoutingHandler {
	h := &RoutingHandler{configSvc: configSvc}
	if len(auditSvc) > 0 {
		h.auditSvc = auditSvc[0]
	}
	return h
}

func (h *RoutingHandler) Get(c *gin.Context) {
	nodeID, ok := parseOptionalNodeID(c)
	if !ok {
		return
	}
	cfg, err := h.configSvc.GetRoutingConfigByNode(c.Request.Context(), nodeID)
	if err != nil {
		writeDomainError(c, err, "failed to get routing config")
		return
	}
	c.JSON(http.StatusOK, cfg)
}

func (h *RoutingHandler) Save(c *gin.Context) {
	nodeID, ok := parseOptionalNodeID(c)
	if !ok {
		return
	}
	cfg, ok := bindJSON[domain.RoutingConfig](c)
	if !ok {
		return
	}

	if err := h.configSvc.SaveRoutingConfigByNode(c.Request.Context(), nodeID, &cfg); err != nil {
		writeDomainError(c, err, "failed to save routing config")
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionRoutingSave, "routing", "保存分流路由规则", "SUCCESS")

	c.JSON(http.StatusOK, cfg)
}
