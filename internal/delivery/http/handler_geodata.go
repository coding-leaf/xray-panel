package http

import (
	"errors"
	"net/http"

	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type GeoDataHandler struct {
	geoSvc  *service.GeoDataService
	nodeSvc *service.NodeService
}

func NewGeoDataHandler(geoSvc *service.GeoDataService) *GeoDataHandler {
	return &GeoDataHandler{geoSvc: geoSvc}
}

// WithNodeService attaches NodeService for on-demand remote node GeoData updates.
func (h *GeoDataHandler) WithNodeService(nodeSvc *service.NodeService) *GeoDataHandler {
	h.nodeSvc = nodeSvc
	return h
}

func (h *GeoDataHandler) GetStatus(c *gin.Context) {
	status, err := h.geoSvc.GetStatus(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to get geodata status", err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *GeoDataHandler) GetProgress(c *gin.Context) {
	progress := h.geoSvc.GetProgress()
	c.JSON(http.StatusOK, progress)
}

func (h *GeoDataHandler) UpdateGeoData(c *gin.Context) {
	nodeID, ok := parseOptionalNodeID(c)
	if !ok {
		return
	}
	if nodeID > 0 {
		if h.nodeSvc == nil {
			writeInternalError(c, "node service not configured", errors.New("node service not configured"))
			return
		}
		resp, err := h.nodeSvc.RequestNodeGeoUpdate(c.Request.Context(), nodeID)
		if err != nil {
			writeDomainError(c, err, "failed to trigger remote geodata update")
			return
		}
		c.JSON(http.StatusAccepted, resp)
		return
	}

	if err := h.geoSvc.TriggerUpdate(); err != nil {
		if errors.Is(err, service.ErrGeoDataShuttingDown) {
			writeJSONError(c, http.StatusServiceUnavailable, ErrCodeServiceUnavailable, err.Error())
			return
		}
		writeDomainError(c, err, "failed to trigger geodata update")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"message": "GeoData 规则库更新任务已在后台启动"})
}
