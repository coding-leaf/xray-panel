package telegram

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"panel/internal/domain"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (h *BotHandler) handleCallbackQuery(ctx context.Context, cb *tgbotapi.CallbackQuery) {
	if cb == nil {
		return
	}

	h.adapter.mu.RLock()
	adminChatID := h.adapter.adminChatID
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	// 1. 鉴权守卫：adminChatID 校验
	if adminChatID == 0 {
		alertMsg := fmt.Sprintf("⚠️ 面板尚未绑定管理员 Chat ID。\n您的 Telegram ID: %d", cb.From.ID)
		cfg := tgbotapi.NewCallbackWithAlert(cb.ID, alertMsg)
		if _, err := bot.Request(cfg); err != nil {
			slog.Warn("Failed to send unbound admin callback alert", slog.String("error", err.Error()))
		}
		return
	}

	if cb.From.ID != adminChatID {
		cfg := tgbotapi.NewCallbackWithAlert(cb.ID, "⛔ 无权操作")
		if _, err := bot.Request(cfg); err != nil {
			slog.Warn("Failed to send unauthorized callback alert", slog.String("error", err.Error()))
		}
		return
	}

	// 2. TryLock 防并发连击保护
	if !h.actionMu.TryLock() {
		cfg := tgbotapi.NewCallback(cb.ID, "⚠️ 操作正在执行中，请勿重复点击")
		cfg.ShowAlert = false
		if _, err := bot.Request(cfg); err != nil {
			slog.Warn("Failed to send duplicate-click callback response", slog.String("error", err.Error()))
		}
		return
	}
	defer h.actionMu.Unlock()

	answered := false
	answer := func(text string, showAlert bool) {
		if answered {
			return
		}
		answered = true
		cfg := tgbotapi.NewCallback(cb.ID, text)
		cfg.ShowAlert = showAlert
		if _, err := bot.Request(cfg); err != nil {
			slog.Warn("Failed to answer telegram callback query", slog.String("error", err.Error()))
		}
	}
	defer func() {
		if !answered {
			answer("", false)
		}
	}()

	domainName, action, targetID, err := ParseCallbackData(cb.Data)
	if err != nil {
		answer("❌ 无效的指令数据", true)
		return
	}

	if cb.Message == nil {
		return
	}
	chatID := cb.Message.Chat.ID
	msgID := cb.Message.MessageID

	switch domainName {
	case "status":
		switch action {
		case "refresh":
			text, keyboard := h.renderCurrentStatusCard(ctx)
			h.editMessage(chatID, msgID, text, &keyboard)
			answer("✅ 状态指标已刷新", false)

		case "restart":
			answer("⏳ 正在重启 Xray 服务...", false)
			if h.xrayManager != nil {
				if err := h.xrayManager.RestartService(ctx); err != nil {
					slog.Warn("Failed to restart Xray service from telegram callback", slog.String("error", err.Error()))
					h.reply(chatID, "❌ 重启 Xray 服务失败: "+html.EscapeString(err.Error()))
					return
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
			text, keyboard := h.renderCurrentStatusCard(ctx)
			h.editMessage(chatID, msgID, text, &keyboard)

		default:
			answer("❓ 未知操作", true)
		}

	case "user":
		if h.userSvc == nil {
			answer("❌ 用户服务未就绪", true)
			return
		}

		switch action {
		case "toggle":
			user, err := h.userSvc.GetByID(ctx, targetID)
			if err != nil || user == nil {
				answer("❌ 用户不存在", true)
				return
			}
			newEnabled := !user.Enabled
			updatedUser, err := h.userSvc.SetUserEnabled(ctx, targetID, newEnabled)
			if err != nil {
				answer(fmt.Sprintf("❌ 操作失败: %s", err.Error()), true)
				return
			}
			text, keyboard := RenderUserCard(updatedUser, h.publicURL)
			h.editMessage(chatID, msgID, text, &keyboard)
			statusStr := "已启用"
			if !updatedUser.Enabled {
				statusStr = "已禁用"
			}
			answer(fmt.Sprintf("✅ 用户 %s %s", updatedUser.Email, statusStr), false)

		case "reset":
			if err := h.userSvc.ResetTraffic(ctx, targetID); err != nil {
				answer(fmt.Sprintf("❌ 重置失败: %s", err.Error()), true)
				return
			}
			user, err := h.userSvc.GetByID(ctx, targetID)
			if err != nil || user == nil {
				answer("❌ 用户不存在", true)
				return
			}
			text, keyboard := RenderUserCard(user, h.publicURL)
			h.editMessage(chatID, msgID, text, &keyboard)
			answer(fmt.Sprintf("✅ 用户 %s 流量已重置", user.Email), false)

		case "sub":
			user, err := h.userSvc.GetByID(ctx, targetID)
			if err != nil || user == nil {
				answer("❌ 用户不存在", true)
				return
			}
			subURL := fmt.Sprintf("%s/sub/%s", strings.TrimRight(h.publicURL, "/"), user.SubToken)
			answer(fmt.Sprintf("🔗 专属订阅链接:\n%s", subURL), true)

		case "refresh":
			user, err := h.userSvc.GetByID(ctx, targetID)
			if err != nil || user == nil {
				answer("❌ 用户不存在", true)
				return
			}
			text, keyboard := RenderUserCard(user, h.publicURL)
			h.editMessage(chatID, msgID, text, &keyboard)
			answer("✅ 用户状态已刷新", false)

		default:
			answer("❓ 未知操作", true)
		}

	default:
		answer("❓ 未知领域指令", true)
	}
}

func (h *BotHandler) renderCurrentStatusCard(ctx context.Context) (string, tgbotapi.InlineKeyboardMarkup) {
	var metrics *domain.SystemMetrics
	if h.monitor != nil {
		metrics, _ = h.monitor.GetSystemMetrics(ctx)
	}
	var svcStatus domain.ServiceStatus
	var xrayVer string
	if h.xrayManager != nil {
		svcStatus, _ = h.xrayManager.GetServiceStatus(ctx)
		xrayVer, _ = h.xrayManager.GetVersion(ctx)
	}
	return RenderStatusCard(metrics, svcStatus, xrayVer, time.Now())
}

// ParseCallbackData 解析 Telegram 内联按钮的回调数据
func ParseCallbackData(data string) (domain string, action string, targetID uint, err error) {
	if len(data) > 64 {
		return "", "", 0, fmt.Errorf("回调数据超出 64 字节长度限制")
	}
	parts := strings.Split(data, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return "", "", 0, fmt.Errorf("无效的回调数据格式")
	}

	domain = parts[0]
	action = parts[1]
	if domain == "" || action == "" {
		return "", "", 0, fmt.Errorf("回调 domain 或 action 不能为空")
	}

	if domain == "user" {
		if len(parts) != 3 {
			return "", "", 0, fmt.Errorf("用户操作必须指定用户 ID")
		}
		id, parseErr := strconv.ParseUint(parts[2], 10, 64)
		if parseErr != nil || id == 0 {
			return "", "", 0, fmt.Errorf("无效的用户 ID: %s", parts[2])
		}
		targetID = uint(id)
		return domain, action, targetID, nil
	}

	if len(parts) == 3 {
		id, parseErr := strconv.ParseUint(parts[2], 10, 64)
		if parseErr != nil {
			return "", "", 0, fmt.Errorf("无效的目标 ID: %s", parts[2])
		}
		targetID = uint(id)
	}

	return domain, action, targetID, nil
}
