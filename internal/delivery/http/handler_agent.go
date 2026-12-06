package http

import (
	"errors"
	"net/http"
	"strings"

	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type AgentHandler struct {
	nodeSvc *service.NodeService
}

func NewAgentHandler(nodeSvc *service.NodeService) *AgentHandler {
	return &AgentHandler{nodeSvc: nodeSvc}
}

func (h *AgentHandler) Sync(c *gin.Context) {
	nodeID, ok := GetAgentNodeID(c)
	if !ok {
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "unauthorized agent")
		return
	}

	req, ok := bindJSON[domain.AgentSyncRequest](c)
	if !ok {
		return
	}

	resp, err := h.nodeSvc.HandleAgentSync(c.Request.Context(), nodeID, &req)
	if err != nil {
		if errors.Is(err, domain.ErrForbidden) {
			writeJSONError(c, http.StatusForbidden, ErrCodeForbidden, "node is disabled")
			return
		}
		if errors.Is(err, domain.ErrNotFound) {
			writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "invalid agent node")
			return
		}
		writeDomainError(c, err, "agent sync failed")
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *AgentHandler) ReportCommandResult(c *gin.Context) {
	nodeID, ok := GetAgentNodeID(c)
	if !ok {
		writeJSONError(c, http.StatusUnauthorized, ErrCodeUnauthorized, "unauthorized agent")
		return
	}

	cmdID := strings.TrimSpace(c.Param("id"))
	if cmdID == "" {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "invalid command id")
		return
	}

	res, ok := bindJSON[domain.AgentCommandResult](c)
	if !ok {
		return
	}

	bodyID := strings.TrimSpace(res.ID)
	if bodyID == "" {
		res.ID = cmdID
	} else if bodyID != cmdID {
		writeJSONError(c, http.StatusBadRequest, ErrCodeInvalidInput, "command id mismatch")
		return
	}

	if err := h.nodeSvc.ReportAgentCommandResult(c.Request.Context(), nodeID, &res); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			writeJSONError(c, http.StatusNotFound, ErrCodeNotFound, "command not found")
			return
		}
		writeDomainError(c, err, "failed to record agent command result")
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}
