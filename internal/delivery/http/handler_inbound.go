package http

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type InboundHandler struct {
	configSvc         *service.ConfigService
	auditSvc          *service.AuditLogService
	realityMonitorSvc *service.RealityMonitorService
}

func NewInboundHandler(configSvc *service.ConfigService, auditSvc *service.AuditLogService, realityMonitorSvc ...*service.RealityMonitorService) *InboundHandler {
	h := &InboundHandler{
		configSvc: configSvc,
		auditSvc:  auditSvc,
	}
	if len(realityMonitorSvc) > 0 {
		h.realityMonitorSvc = realityMonitorSvc[0]
	}
	return h
}

func (h *InboundHandler) List(c *gin.Context) {
	inbounds, err := h.configSvc.ListInbounds(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to list inbounds", err)
		return
	}
	if strings.TrimSpace(c.Query("nodeId")) != "" {
		nodeID, ok := parseOptionalNodeID(c)
		if !ok {
			return
		}
		filtered := make([]domain.Inbound, 0)
		for _, ib := range inbounds {
			if ib.NodeID == nodeID {
				filtered = append(filtered, ib)
			}
		}
		inbounds = filtered
	}
	c.JSON(http.StatusOK, inbounds)
}

func (h *InboundHandler) Create(c *gin.Context) {
	in, ok := bindJSON[domain.Inbound](c)
	if !ok {
		return
	}

	if err := h.configSvc.CreateInbound(c.Request.Context(), &in); err != nil {
		writeDomainError(c, err, "failed to create inbound")
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionInboundCreate, in.Tag, fmt.Sprintf("创建入站节点: %s (端口: %d, 协议: %s)", in.Tag, in.Port, in.Protocol), "SUCCESS")

	c.JSON(http.StatusCreated, in)
}

func (h *InboundHandler) Update(c *gin.Context) {
	in, ok := bindJSON[domain.Inbound](c)
	if !ok {
		return
	}

	if strings.TrimSpace(c.Param("id")) != "" {
		id, ok := parsePositiveUintID(c, "id", "inbound id")
		if !ok {
			return
		}
		in.ID = id
	}

	if in.ID == 0 {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "inbound id is required")
		return
	}

	if err := h.configSvc.UpdateInbound(c.Request.Context(), &in); err != nil {
		writeDomainError(c, err, "failed to update inbound")
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionInboundUpdate, in.Tag, fmt.Sprintf("更新入站节点: %s (端口: %d, 协议: %s)", in.Tag, in.Port, in.Protocol), "SUCCESS")

	c.JSON(http.StatusOK, in)
}

func (h *InboundHandler) Delete(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "inbound id")
	if !ok {
		return
	}

	if err := h.configSvc.DeleteInbound(c.Request.Context(), id); err != nil {
		writeDomainError(c, err, "failed to delete inbound")
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionInboundDelete, strconv.FormatUint(uint64(id), 10), fmt.Sprintf("删除入站节点 ID: %d", id), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": "inbound deleted"})
}

func (h *InboundHandler) GenerateRealityKey(c *gin.Context) {
	pair, err := h.configSvc.GenerateRealityKeyPair()
	if err != nil {
		writeInternalError(c, "failed to generate reality key pair", err)
		return
	}
	c.JSON(http.StatusOK, pair)
}

// GetRealityStatus retrieves the latest aggregated Reality disguise domain status.
func (h *InboundHandler) GetRealityStatus(c *gin.Context) {
	if h.realityMonitorSvc == nil {
		c.JSON(http.StatusOK, domain.RealitySummaryStatus{
			Items: []domain.RealityCheckItem{},
		})
		return
	}

	summary := h.realityMonitorSvc.GetStatus()
	c.JSON(http.StatusOK, summary)
}

// TriggerRealityCheck immediately triggers an active probe check for all Reality inbounds.
func (h *InboundHandler) TriggerRealityCheck(c *gin.Context) {
	if h.realityMonitorSvc == nil {
		c.JSON(http.StatusOK, domain.RealitySummaryStatus{
			Items: []domain.RealityCheckItem{},
		})
		return
	}

	summary, err := h.realityMonitorSvc.CheckAll(c.Request.Context())
	if err != nil {
		writeInternalError(c, "reality check failed", err)
		return
	}

	c.JSON(http.StatusOK, summary)
}
