package http

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

const (
	auditActionNodeCreate       = "NODE_CREATE"
	auditActionNodeUpdate       = "NODE_UPDATE"
	auditActionNodeDelete       = "NODE_DELETE"
	auditActionNodeRotateToken  = "NODE_ROTATE_TOKEN"
	auditActionNodeResetTraffic = "NODE_RESET_TRAFFIC"
	auditActionNodeAgentUpgrade = "node_agent_upgrade"
)

type NodeHandler struct {
	nodeSvc  *service.NodeService
	auditSvc *service.AuditLogService
}

func NewNodeHandler(nodeSvc *service.NodeService, auditSvc ...*service.AuditLogService) *NodeHandler {
	h := &NodeHandler{nodeSvc: nodeSvc}
	if len(auditSvc) > 0 {
		h.auditSvc = auditSvc[0]
	}
	return h
}

func parseNodeOrMasterIDParam(c *gin.Context, name string) (uint, bool) {
	return parseUintParam(c, name, "node id", true)
}

func (h *NodeHandler) List(c *gin.Context) {
	nodes, err := h.nodeSvc.ListNodes(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to list nodes", err)
		return
	}
	c.JSON(http.StatusOK, nodes)
}

func (h *NodeHandler) Get(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	node, err := h.nodeSvc.GetNode(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to get node")
		return
	}
	c.JSON(http.StatusOK, node)
}

func (h *NodeHandler) Create(c *gin.Context) {
	dto, ok := bindJSON[domain.CreateNodeDTO](c)
	if !ok {
		return
	}

	res, err := h.nodeSvc.CreateNode(c.Request.Context(), dto)
	if err != nil {
		writeDomainError(c, err, "failed to create node")
		return
	}

	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private")
	h.auditSvc.RecordFromGin(c, auditActionNodeCreate, res.Name, fmt.Sprintf("创建节点: %s (%s)", res.Name, res.Host), "SUCCESS")
	c.JSON(http.StatusCreated, res)
}

func (h *NodeHandler) Update(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	dto, ok := bindJSON[domain.UpdateNodeDTO](c)
	if !ok {
		return
	}

	node, err := h.nodeSvc.UpdateNode(c.Request.Context(), id, dto)
	if err != nil {
		writeDomainError(c, err, "failed to update node")
		return
	}

	h.auditSvc.RecordFromGin(c, auditActionNodeUpdate, node.Name, fmt.Sprintf("更新节点 ID %d: %s", node.ID, node.Name), "SUCCESS")
	c.JSON(http.StatusOK, node)
}

func (h *NodeHandler) Dependencies(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	deps, err := h.nodeSvc.GetNodeDependencies(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to get node dependencies")
		return
	}
	c.JSON(http.StatusOK, deps)
}

func (h *NodeHandler) Delete(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	action := strings.TrimSpace(c.Query("action"))
	deletedTags, err := h.nodeSvc.DeleteNodeWithAction(c.Request.Context(), id, action)
	if err != nil {
		writeDomainError(c, err, "failed to delete node")
		return
	}

	if deletedTags == nil {
		deletedTags = []string{}
	}
	detail := fmt.Sprintf("删除节点 ID: %d", id)
	if action == "cascade" {
		if len(deletedTags) > 0 {
			detail = fmt.Sprintf("级联删除节点 ID: %d (同步删除入站: %s)", id, strings.Join(deletedTags, ", "))
		} else {
			detail = fmt.Sprintf("级联删除节点 ID: %d", id)
		}
	}
	h.auditSvc.RecordFromGin(c, auditActionNodeDelete, strconv.FormatUint(uint64(id), 10), detail, "SUCCESS")
	c.JSON(http.StatusOK, gin.H{
		"message":            "node deleted",
		"deletedInboundTags": deletedTags,
	})
}

func (h *NodeHandler) RotateToken(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	res, err := h.nodeSvc.RotateToken(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to rotate node token")
		return
	}

	c.Header("Cache-Control", "no-store, no-cache, must-revalidate, private")
	h.auditSvc.RecordFromGin(c, auditActionNodeRotateToken, strconv.FormatUint(uint64(id), 10), fmt.Sprintf("轮换节点 ID %d Token", id), "SUCCESS")
	c.JSON(http.StatusOK, res)
}

func (h *NodeHandler) ResetTraffic(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	node, err := h.nodeSvc.ResetNodeCycleTraffic(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to reset node traffic")
		return
	}

	h.auditSvc.RecordFromGin(c, auditActionNodeResetTraffic, node.Name, fmt.Sprintf("重置节点周期流量 ID %d: %s", node.ID, node.Name), "SUCCESS")
	c.JSON(http.StatusOK, node)
}

func (h *NodeHandler) InstallScript(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}

	masterURL := c.Query("masterUrl")
	if masterURL == "" {
		masterURL = middleware.ResolveRequestOrigin(c)
	}

	script, err := h.nodeSvc.RenderInstallScript(c.Request.Context(), id, masterURL)
	if err != nil {
		writeDomainError(c, err, "failed to render node install script")
		return
	}

	if c.Query("format") == "raw" {
		c.String(http.StatusOK, script)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"nodeId": id,
		"script": script,
	})
}

func (h *NodeHandler) GetCommandStatus(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}
	commandID := strings.TrimSpace(c.Param("commandId"))
	if commandID == "" {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "invalid command id")
		return
	}

	snap, err := h.nodeSvc.GetNodeCommandStatus(c.Request.Context(), id, commandID)
	if err != nil {
		writeDomainError(c, err, "failed to get node command status")
		return
	}

	c.JSON(http.StatusOK, snap)
}

func (h *NodeHandler) TriggerAgentUpgrade(c *gin.Context) {
	id, ok := parsePositiveUintID(c, "id", "node id")
	if !ok {
		return
	}

	var req domain.AgentUpgradeRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, err.Error())
			return
		}
	}

	res, err := h.nodeSvc.TriggerAgentUpgrade(c.Request.Context(), id, req)
	if err != nil {
		writeDomainError(c, err, "failed to trigger agent upgrade")
		return
	}

	detail := fmt.Sprintf("下发节点 ID %d Agent OTA 升级指令 (%s)", id, res.CommandID)
	if strings.TrimSpace(req.DownloadURL) != "" {
		detail = fmt.Sprintf("下发节点 ID %d Agent OTA 升级指令 (%s, 自定义源)", id, res.CommandID)
	}
	h.auditSvc.RecordFromGin(c, auditActionNodeAgentUpgrade, strconv.FormatUint(uint64(id), 10), detail, "SUCCESS")
	c.JSON(http.StatusOK, res)
}

func (h *NodeHandler) GetOutboundRTT(c *gin.Context) {
	id, ok := parseNodeOrMasterIDParam(c, "id")
	if !ok {
		return
	}

	res, err := h.nodeSvc.GetNodeOutboundRTT(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to get outbound rtt")
		return
	}

	c.JSON(http.StatusOK, res)
}

func (h *NodeHandler) ProbeOutboundRTT(c *gin.Context) {
	id, ok := parseNodeOrMasterIDParam(c, "id")
	if !ok {
		return
	}

	res, err := h.nodeSvc.TriggerNodeOutboundProbe(c.Request.Context(), id)
	if err != nil {
		writeDomainError(c, err, "failed to probe outbound rtt")
		return
	}

	c.JSON(http.StatusOK, res)
}
