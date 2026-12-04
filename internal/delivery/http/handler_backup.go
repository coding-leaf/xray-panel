package http

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"

	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type BackupHandler struct {
	backupSvc *service.BackupService
}

func NewBackupHandler(backupSvc *service.BackupService) *BackupHandler {
	return &BackupHandler{
		backupSvc: backupSvc,
	}
}

func extractOperator(c *gin.Context) string {
	if u, exists := c.Get("username"); exists {
		if str, ok := u.(string); ok && str != "" {
			return str
		}
	}
	return "admin"
}

func (h *BackupHandler) GetStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	status, err := h.backupSvc.GetStatus(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to load backup status", err)
		return
	}
	c.JSON(http.StatusOK, status)
}

func (h *BackupHandler) Download(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	format := c.DefaultQuery("format", "gz")
	operator := extractOperator(c)
	clientIP := middleware.GetRealClientIP(c)

	streamStarted := false
	err := h.backupSvc.DownloadSnapshot(c.Request.Context(), format, operator, clientIP, func(fileName, contentType string, size int64, r io.Reader) error {
		streamStarted = true
		c.Header("Cache-Control", "no-store")
		c.Header("Content-Type", contentType)
		c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fileName))
		if size >= 0 {
			c.Header("Content-Length", strconv.FormatInt(size, 10))
		}
		c.Status(http.StatusOK)
		_, copyErr := io.Copy(c.Writer, r)
		return copyErr
	})
	if err != nil {
		if streamStarted {
			return
		}
		if errors.Is(err, domain.ErrInvalidInput) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, domain.ErrBackupInProgress) {
			c.JSON(http.StatusConflict, gin.H{"error": "已有备份任务正在执行，请稍后再试"})
			return
		}
		writeInternalError(c, "failed to export database backup", err)
	}
}

func (h *BackupHandler) SendToTelegram(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	operator := extractOperator(c)
	clientIP := middleware.GetRealClientIP(c)

	res, err := h.backupSvc.SendToTelegram(c.Request.Context(), operator, clientIP)
	if err != nil {
		if errors.Is(err, domain.ErrTelegramNotConfigured) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Telegram Bot Token 或管理员 Chat ID 未配置"})
			return
		}
		if errors.Is(err, domain.ErrBackupInProgress) {
			c.JSON(http.StatusConflict, gin.H{"error": "已有备份任务正在执行，请稍后再试"})
			return
		}
		if errors.Is(err, domain.ErrBackupTooLarge) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "压缩备份体积超过 Telegram 50MB 上传上限，请改为面板直接下载"})
			return
		}
		writeInternalError(c, "failed to send backup to telegram", err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *BackupHandler) Verify(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "上传文件超过 10MB 大小限制"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "请上传有效的 .db 或 .db.gz 备份文件"})
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无法读取上传的备份文件"})
		return
	}
	defer f.Close()

	operator := extractOperator(c)
	clientIP := middleware.GetRealClientIP(c)

	res, err := h.backupSvc.VerifyBackup(c.Request.Context(), f, fileHeader.Filename, operator, clientIP)
	if err != nil {
		if errors.Is(err, domain.ErrBackupInvalid) || errors.Is(err, domain.ErrBackupTooLarge) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		writeInternalError(c, "failed to verify backup file", err)
		return
	}
	c.JSON(http.StatusOK, res)
}
