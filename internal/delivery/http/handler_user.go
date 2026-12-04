package http

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"panel/internal/delivery/http/middleware"
	"panel/internal/domain"
	"panel/internal/service"

	"github.com/gin-gonic/gin"
)

type UserHandler struct {
	userSvc    *service.UserService
	subSvc     *service.SubService
	auditSvc   *service.AuditLogService
	ipLimitSvc *service.IPLimitService
}

func NewUserHandler(userSvc *service.UserService, subSvc *service.SubService, auditSvc ...*service.AuditLogService) *UserHandler {
	h := &UserHandler{
		userSvc: userSvc,
		subSvc:  subSvc,
	}
	if len(auditSvc) > 0 {
		h.auditSvc = auditSvc[0]
	}
	return h
}

// WithIPLimitService 链式注入 IPLimitService 以丰富 /users/speeds 的在线 IP 与临时限流视图
func (h *UserHandler) WithIPLimitService(ipLimitSvc *service.IPLimitService) *UserHandler {
	h.ipLimitSvc = ipLimitSvc
	return h
}

func (h *UserHandler) List(c *gin.Context) {
	users, err := h.userSvc.ListUsers(c.Request.Context())
	if err != nil {
		writeInternalError(c, "failed to list users", err)
		return
	}
	c.JSON(http.StatusOK, users)
}

func (h *UserHandler) Create(c *gin.Context) {
	var req service.CreateUserDTO
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	user, err := h.userSvc.CreateUser(c.Request.Context(), req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserCreate, user.Email, fmt.Sprintf("创建用户: %s (UUID: %s)", user.Email, user.UUID), "SUCCESS")

	c.JSON(http.StatusCreated, user)
}

func (h *UserHandler) Update(c *gin.Context) {
	var dto domain.UpdateUserDTO
	if err := c.ShouldBindJSON(&dto); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	user, err := h.userSvc.UpdateUser(c.Request.Context(), uint(id), dto)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		if errors.Is(err, domain.ErrAlreadyExists) {
			c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
			return
		}
		if errors.Is(err, domain.ErrInvalidInput) {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		writeInternalError(c, "failed to update user", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserUpdate, user.Email, fmt.Sprintf("更新用户 ID %d: %s", user.ID, user.Email), "SUCCESS")

	c.JSON(http.StatusOK, user)
}

func (h *UserHandler) Delete(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	if err := h.userSvc.DeleteUser(c.Request.Context(), uint(id)); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to delete user", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserDelete, idStr, fmt.Sprintf("删除用户 ID: %d", id), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": "user deleted"})
}

func (h *UserHandler) ResetTraffic(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	if err := h.userSvc.ResetTraffic(c.Request.Context(), uint(id)); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to reset user traffic", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserResetTraffic, idStr, fmt.Sprintf("重置用户 ID %d 的流量", id), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": "traffic reset successfully"})
}

func (h *UserHandler) GetShareLink(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	baseURL := middleware.ResolveRequestOrigin(c)

	shareInfo, err := h.subSvc.GetUserShareInfo(c.Request.Context(), uint(id), baseURL)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to generate share link", err)
		return
	}

	c.JSON(http.StatusOK, shareInfo)
}

func (h *UserHandler) GetTrafficHistory(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	daysStr := c.DefaultQuery("days", "30")
	days, _ := strconv.Atoi(daysStr)
	if days <= 0 {
		days = 30
	}

	history, err := h.userSvc.GetTrafficHistory(c.Request.Context(), uint(id), days)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to get traffic history", err)
		return
	}

	c.JSON(http.StatusOK, history)
}

func (h *UserHandler) ResetToken(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	user, err := h.userSvc.ResetSubToken(c.Request.Context(), uint(id))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to reset subscription token", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserResetToken, user.Email, fmt.Sprintf("重置用户 %s 的订阅 Token", user.Email), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{
		"subToken": user.SubToken,
		"uuid":     user.UUID,
		"message":  "订阅重置成功，旧连接已断开",
	})
}

type BatchRenewRequest struct {
	IDs  []uint `json:"ids" binding:"required"`
	Days int    `json:"days" binding:"required"`
}

func (h *UserHandler) BatchRenew(c *gin.Context) {
	var req BatchRenewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.userSvc.BatchRenew(c.Request.Context(), req.IDs, req.Days); err != nil {
		writeInternalError(c, "batch renew failed", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserBatchRenew, fmt.Sprintf("%d 位用户", len(req.IDs)), fmt.Sprintf("成功为 %d 位用户延期 %d 天", len(req.IDs), req.Days), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("成功为 %d 位用户延期 %d 天", len(req.IDs), req.Days)})
}

type BatchIDsRequest struct {
	IDs []uint `json:"ids" binding:"required"`
}

func (h *UserHandler) BatchResetTraffic(c *gin.Context) {
	var req BatchIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.userSvc.BatchResetTraffic(c.Request.Context(), req.IDs); err != nil {
		writeInternalError(c, "batch reset traffic failed", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserResetTraffic, fmt.Sprintf("%d 位用户", len(req.IDs)), fmt.Sprintf("成功批量重置 %d 位用户的已用流量", len(req.IDs)), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("成功重置 %d 位用户的已用流量", len(req.IDs))})
}

type BatchStatusRequest struct {
	IDs     []uint `json:"ids" binding:"required"`
	Enabled bool   `json:"enabled"`
}

func (h *UserHandler) BatchStatus(c *gin.Context) {
	var req BatchStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.userSvc.BatchSetStatus(c.Request.Context(), req.IDs, req.Enabled); err != nil {
		writeInternalError(c, "batch update user status failed", err)
		return
	}

	action := "启用"
	if !req.Enabled {
		action = "禁用"
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserBatchStatus, fmt.Sprintf("%d 位用户", len(req.IDs)), fmt.Sprintf("成功批量%s %d 位用户", action, len(req.IDs)), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("成功%s %d 位用户", action, len(req.IDs))})
}

func (h *UserHandler) BatchDelete(c *gin.Context) {
	var req BatchIDsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.userSvc.BatchDelete(c.Request.Context(), req.IDs); err != nil {
		writeInternalError(c, "batch delete failed", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionUserDelete, fmt.Sprintf("%d 位用户", len(req.IDs)), fmt.Sprintf("成功批量删除 %d 位用户", len(req.IDs)), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{"message": fmt.Sprintf("成功删除 %d 位用户", len(req.IDs))})
}

// Unsuspend 手动解除用户 IP 超限临时限流，立即恢复访问并失效远端缓存
func (h *UserHandler) Unsuspend(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user id"})
		return
	}

	user, err := h.userSvc.UnsuspendUser(c.Request.Context(), uint(id))
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
			return
		}
		writeInternalError(c, "failed to unsuspend user", err)
		return
	}

	h.auditSvc.RecordFromGin(c, domain.ActionIPLimitUnsuspend, user.Email, fmt.Sprintf("手动解除用户 %s 的 IP 超限临时限流", user.Email), "SUCCESS")

	c.JSON(http.StatusOK, gin.H{
		"message": "已解除临时限流并恢复访问",
		"user":    user,
	})
}

// GetSpeeds 纯内存瞬时速率、在线 IP 与临时限流状态查询接口
func (h *UserHandler) GetSpeeds(c *gin.Context) {
	speeds := domain.GetAllUserRuntimeSpeeds()
	if h.ipLimitSvc != nil {
		speeds = h.ipLimitSvc.EnrichUserSpeeds(c.Request.Context(), speeds)
	}
	c.JSON(http.StatusOK, speeds)
}
