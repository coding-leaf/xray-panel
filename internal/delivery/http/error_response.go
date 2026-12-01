package http

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"
)

func writeInternalError(c *gin.Context, publicMsg string, err error) {
	slog.ErrorContext(c.Request.Context(), publicMsg, slog.Any("error", err))
	c.JSON(http.StatusInternalServerError, gin.H{"error": publicMsg})
}
