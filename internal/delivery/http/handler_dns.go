package http

import (
	"net/http"

	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type DNSHandler struct {
	configSvc *service.ConfigService
}

func NewDNSHandler(configSvc *service.ConfigService) *DNSHandler {
	return &DNSHandler{configSvc: configSvc}
}

func (h *DNSHandler) Get(c *gin.Context) {
	nodeID, ok := parseOptionalNodeID(c)
	if !ok {
		return
	}
	cfg, err := h.configSvc.GetDNSConfigByNode(c.Request.Context(), nodeID)
	if err != nil {
		writeDomainError(c, err, "failed to get dns config")
		return
	}
	c.JSON(http.StatusOK, cfg)
}

func (h *DNSHandler) Save(c *gin.Context) {
	nodeID, ok := parseOptionalNodeID(c)
	if !ok {
		return
	}
	cfg, ok := bindJSON[domain.DNSConfig](c)
	if !ok {
		return
	}

	if err := h.configSvc.SaveDNSConfigByNode(c.Request.Context(), nodeID, &cfg); err != nil {
		writeDomainError(c, err, "failed to save dns config")
		return
	}
	c.JSON(http.StatusOK, cfg)
}
