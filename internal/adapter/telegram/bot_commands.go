package telegram

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"panel/internal/domain"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

func (h *BotHandler) handleMessage(ctx context.Context, msg *tgbotapi.Message) {
	h.adapter.mu.RLock()
	adminChatID := h.adapter.adminChatID
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	// 1. 若尚未在后台绑定管理员 Chat ID，向任意交互用户提示其 Chat ID 以便于填入后台
	if adminChatID == 0 {
		text := fmt.Sprintf(
			"👋 <b>欢迎使用 Xray 面板运维机器人</b>\n\n"+
				"🆔 <b>您的 Telegram Chat ID 为:</b> <code>%d</code>\n\n"+
				"💡 <b>请复制上方数字 ID</b>，登录面板并在【系统设置】->【管理员 Chat ID】中填入并保存，即可完成管理员权限绑定！",
			msg.Chat.ID,
		)
		h.reply(msg.Chat.ID, text)
		return
	}

	// 2. 权限校验
	if msg.Chat.ID != adminChatID {
		reply := tgbotapi.NewMessage(msg.Chat.ID, "⛔ 无权使用此机器人。")
		if _, err := bot.Send(reply); err != nil {
			slog.Warn("Failed to send unauthorized telegram reply", slog.Int64("chat_id", msg.Chat.ID), slog.String("error", err.Error()))
		}
		return
	}

	cmd := msg.Command()
	args := strings.TrimSpace(msg.CommandArguments())
	rawText := strings.TrimSpace(msg.Text)

	// 3. 支持快捷菜单按钮文字点击
	if !msg.IsCommand() {
		switch rawText {
		case "📊 系统状态", "📊 状态", "状态":
			cmd = "status"
		case "📈 流量统计", "📈 流量", "流量":
			cmd = "traffic"
		case "🔄 重启 Xray", "🔄 重启服务", "重启":
			cmd = "restart"
		case "❓ 帮助指引", "❓ 帮助", "帮助":
			cmd = "help"
		case "📱 快捷菜单", "菜单":
			cmd = "menu"
		default:
			h.sendMenuWithKeyboard(msg.Chat.ID, "🤖 <b>Xray 独立运维管理机器人</b>\n\n请点击下方快捷按钮或发送指令：")
			return
		}
	}

	switch cmd {
	case "start", "menu", "help":
		text := "🤖 <b>Xray 独立运维管理机器人</b>\n\n" +
			"📊 /status - 查看系统与 Xray 运行状态\n" +
			"🖥️ /nodes - 查看所有节点状态与配额水位\n" +
			"🟠 /nodedrain &lt;id&gt; - 手动摘流指定节点 (draining)\n" +
			"🟢 /noderestore &lt;id&gt; - 手动恢复指定节点 (active)\n" +
			"👤 /user &lt;email&gt; - 查询用户卡片并进行快捷管理\n" +
			"➕ /adduser &lt;email&gt; [GB] [天数] - 创建用户并生成专属订阅\n" +
			"📈 /traffic - 查看用户流量消耗统计\n" +
			"🔗 /sub &lt;email&gt; - 获取指定用户专属订阅\n" +
			"🔄 /restart - 重启 Xray 核心服务\n" +
			"📱 /menu - 呼出快捷交互键盘\n\n" +
			"<i>可直接点击下方快捷按钮进行操作：</i>"
		h.sendMenuWithKeyboard(msg.Chat.ID, text)

	case "status":
		var metrics *domain.SystemMetrics
		if h.monitor != nil {
			var err error
			metrics, err = h.monitor.GetSystemMetrics(ctx)
			if err != nil {
				h.reply(msg.Chat.ID, "❌ 获取系统指标失败: "+err.Error())
				return
			}
		}
		var svcStatus domain.ServiceStatus
		var xrayVer string
		if h.xrayManager != nil {
			var err error
			svcStatus, err = h.xrayManager.GetServiceStatus(ctx)
			if err != nil {
				slog.Warn("Failed to query Xray service status for telegram /status", slog.String("error", err.Error()))
			}
			xrayVer, err = h.xrayManager.GetVersion(ctx)
			if err != nil {
				slog.Warn("Failed to query Xray version for telegram /status", slog.String("error", err.Error()))
			}
		}

		text, keyboard := RenderStatusCard(metrics, svcStatus, xrayVer, time.Now())
		h.replyWithKeyboard(msg.Chat.ID, text, keyboard)

	case "user":
		if args == "" {
			h.reply(msg.Chat.ID, "用法: <code>/user &lt;email&gt;</code>\n示例: <code>/user test@example.com</code>")
			return
		}
		email := strings.TrimSpace(args)
		var user *domain.User
		var err error
		if h.userSvc != nil {
			user, err = h.userSvc.GetByEmail(ctx, email)
		} else if h.userRepo != nil {
			user, err = h.userRepo.GetByEmail(ctx, email)
		}
		if err != nil || user == nil {
			h.reply(msg.Chat.ID, fmt.Sprintf("❌ 未找到用户: <code>%s</code>", email))
			return
		}
		text, keyboard := RenderUserCard(user, h.publicURL)
		h.replyWithKeyboard(msg.Chat.ID, text, keyboard)

	case "adduser":
		email, totalBytes, expireDays, err := ParseAddUserCommand(args)
		if err != nil {
			h.reply(msg.Chat.ID, fmt.Sprintf("❌ 参数错误: %s", err.Error()))
			return
		}

		if h.userSvc == nil {
			h.reply(msg.Chat.ID, "❌ 用户服务未就绪")
			return
		}

		var activeTags []string
		if h.inboundRepo != nil {
			inbounds, inErr := h.inboundRepo.ListAll(ctx)
			if inErr == nil {
				for _, in := range inbounds {
					if in.Enabled {
						activeTags = append(activeTags, in.Tag)
					}
				}
			}
		}

		if len(activeTags) == 0 {
			h.reply(msg.Chat.ID, "❌ 创建失败: 当前无可用或启用的入站节点，请先在面板添加入站节点")
			return
		}

		dto := domain.CreateUserDTO{
			Email:       email,
			TotalBytes:  totalBytes,
			ExpireDays:  expireDays,
			InboundTags: activeTags,
		}

		user, err := h.userSvc.CreateUser(ctx, dto)
		if err != nil {
			h.reply(msg.Chat.ID, fmt.Sprintf("❌ 创建用户失败: %s", err.Error()))
			return
		}

		subURL := fmt.Sprintf("%s/sub/%s", strings.TrimRight(h.publicURL, "/"), user.SubToken)
		_, keyboard := RenderUserCard(user, h.publicURL)

		usedGB := float64(user.UpBytes+user.DownBytes) / (1024 * 1024 * 1024)
		totalStr := "无限制"
		if user.TotalBytes > 0 {
			totalStr = fmt.Sprintf("%.2f GB", float64(user.TotalBytes)/(1024*1024*1024))
		}
		expireStr := "永不过期"
		if user.ExpireTime > 0 {
			expireStr = time.UnixMilli(user.ExpireTime).Format("2006-01-02 15:04:05")
		}

		resText := fmt.Sprintf(
			"✅ <b>用户创建成功！</b>\n\n"+
				"📧 <b>邮箱:</b> <code>%s</code>\n"+
				"🔑 <b>UUID:</b> <code>%s</code>\n"+
				"📊 <b>流量配额:</b> %.2f GB / %s\n"+
				"⏳ <b>到期时间:</b> %s\n"+
				"🌐 <b>专属订阅:</b>\n<code>%s</code>",
			user.Email, user.UUID, usedGB, totalStr, expireStr, subURL,
		)

		h.replyWithKeyboard(msg.Chat.ID, resText, keyboard)

	case "traffic":
		users, err := h.userRepo.ListAll(ctx)
		if err != nil {
			h.reply(msg.Chat.ID, "❌ 获取用户列表失败: "+err.Error())
			return
		}

		var sb strings.Builder
		sb.WriteString("📈 <b>用户流量消耗概览</b>\n\n")
		for _, u := range users {
			usedGB := float64(u.UpBytes+u.DownBytes) / (1024 * 1024 * 1024)
			totalGB := float64(u.TotalBytes) / (1024 * 1024 * 1024)
			totalStr := fmt.Sprintf("%.2f GB", totalGB)
			if u.TotalBytes <= 0 {
				totalStr = "无限制"
			}
			state := "🟢"
			if !u.IsActive() {
				state = "🔴"
			}
			sb.WriteString(fmt.Sprintf("%s <code>%s</code>: %.2f GB / %s\n", state, u.Email, usedGB, totalStr))
		}
		h.reply(msg.Chat.ID, sb.String())

	case "sub":
		if args == "" {
			h.reply(msg.Chat.ID, "用法: <code>/sub 用户邮箱</code>\n示例: <code>/sub test@example.com</code>")
			return
		}
		u, err := h.userRepo.GetByEmail(ctx, args)
		if err != nil {
			h.reply(msg.Chat.ID, "❌ 未找到该用户")
			return
		}
		subURL := fmt.Sprintf("%s/sub/%s", strings.TrimRight(h.publicURL, "/"), u.SubToken)
		text := fmt.Sprintf(
			"🔗 <b>用户专属订阅链接</b>\n\n"+
				"👤 <b>用户:</b> <code>%s</code>\n"+
				"🔑 <b>Token:</b> <code>%s</code>\n"+
				"🌐 <b>链接:</b>\n<code>%s</code>",
			u.Email, u.SubToken, subURL,
		)
		h.reply(msg.Chat.ID, text)

	case "restart":
		h.reply(msg.Chat.ID, "⏳ 正在重启 Xray 服务...")
		err := h.xrayManager.RestartService(ctx)
		if err != nil {
			h.reply(msg.Chat.ID, "❌ 重启失败: "+err.Error())
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(1 * time.Second):
		}
		status, err := h.xrayManager.GetServiceStatus(ctx)
		if err != nil {
			slog.Warn("Failed to query Xray service status after telegram /restart", slog.String("error", err.Error()))
			h.reply(msg.Chat.ID, "⚠️ Xray 重启后状态检查失败: "+html.EscapeString(err.Error()))
		} else if status.Active {
			h.reply(msg.Chat.ID, "✅ Xray 服务已成功平滑重启并恢复运行！")
		} else {
			h.reply(msg.Chat.ID, "⚠️ Xray 重启后状态异常: "+status.SubState)
		}

	case "nodes":
		if h.nodeSvc == nil {
			h.reply(msg.Chat.ID, "❌ 节点服务未就绪")
			return
		}
		nodes, err := h.nodeSvc.ListNodes(ctx)
		if err != nil {
			h.reply(msg.Chat.ID, "❌ 获取节点列表失败: "+html.EscapeString(err.Error()))
			return
		}
		if len(nodes) == 0 {
			h.reply(msg.Chat.ID, "🖥️ 暂无已配置的远端节点")
			return
		}
		var sb strings.Builder
		sb.WriteString("🖥️ <b>远端节点状态与配额水位</b>\n\n")
		for _, n := range nodes {
			onlineIcon := "⚪ 离线"
			if !n.Enabled {
				onlineIcon = "⛔ 已禁用"
			} else if n.Online {
				onlineIcon = "🟢 在线"
			}
			used := n.CalcCycleUsedBytes()
			usedGB := float64(used) / (1024 * 1024 * 1024)
			quotaStr := fmt.Sprintf("%.2f GB / 无限制", usedGB)
			if n.TrafficLimitBytes > 0 {
				limitGB := float64(n.TrafficLimitBytes) / (1024 * 1024 * 1024)
				pct := float64(used) * 100.0 / float64(n.TrafficLimitBytes)
				quotaStr = fmt.Sprintf("%.2f GB / %.2f GB (%.1f%%)", usedGB, limitGB, pct)
			}
			state := n.DesiredState
			if state == "" {
				state = domain.NodeStateActive
			}
			reasonSuffix := ""
			if n.AutoStateReason != "" {
				reasonSuffix = fmt.Sprintf(" [%s]", html.EscapeString(n.AutoStateReason))
			}
			sb.WriteString(fmt.Sprintf(
				"#%d <code>%s</code> (%s)\n  状态: %s | 期望: <code>%s</code>%s\n  水位: %s\n",
				n.ID,
				html.EscapeString(n.Name),
				html.EscapeString(n.Region),
				onlineIcon,
				html.EscapeString(state),
				reasonSuffix,
				quotaStr,
			))
		}
		h.reply(msg.Chat.ID, sb.String())

	case "nodedrain":
		h.handleNodeStateCommand(ctx, msg.Chat.ID, "nodedrain", args, domain.NodeStateDraining)

	case "noderestore":
		h.handleNodeStateCommand(ctx, msg.Chat.ID, "noderestore", args, domain.NodeStateActive)

	default:
		h.sendMenuWithKeyboard(msg.Chat.ID, "❓ 未知指令。请使用下方快捷菜单或发送 /help。")
	}
}

func (h *BotHandler) handleNodeStateCommand(ctx context.Context, chatID int64, cmd, args, targetState string) {
	if args == "" {
		h.reply(chatID, fmt.Sprintf("用法: <code>/%s &lt;id&gt;</code>\n示例: <code>/%s 1</code>", cmd, cmd))
		return
	}
	if h.nodeSvc == nil {
		h.reply(chatID, "❌ 节点服务未就绪")
		return
	}
	nodeID, err := strconv.ParseUint(strings.Fields(args)[0], 10, 64)
	if err != nil || nodeID == 0 {
		h.reply(chatID, fmt.Sprintf("❌ 无效的节点 ID: <code>%s</code>", html.EscapeString(args)))
		return
	}
	node, err := h.nodeSvc.SetNodeDesiredState(ctx, uint(nodeID), targetState)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			h.reply(chatID, fmt.Sprintf("❌ 未找到节点 #%d", nodeID))
			return
		}
		h.reply(chatID, "❌ 更新节点状态失败: "+html.EscapeString(err.Error()))
		return
	}
	actionBadge := "🟢 已手动恢复"
	if targetState == domain.NodeStateDraining {
		actionBadge = "🟠 已手动摘流"
	}
	h.reply(chatID, fmt.Sprintf(
		"%s\n\n🖥️ <b>节点:</b> #%d <code>%s</code>\n🚦 <b>期望状态:</b> <code>%s</code>\n📝 <b>原因:</b> <code>%s</code>",
		actionBadge,
		node.ID,
		html.EscapeString(node.Name),
		html.EscapeString(node.DesiredState),
		html.EscapeString(node.AutoStateReason),
	))
}

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

// ParseAddUserCommand 解析 /adduser 参数
func ParseAddUserCommand(args string) (email string, totalBytes int64, expireDays int, err error) {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return "", 0, 0, fmt.Errorf("参数不能为空，用法: /adduser <email> [GB] [天数]")
	}

	parts := strings.Fields(trimmed)
	if len(parts) > 3 {
		return "", 0, 0, fmt.Errorf("参数过多，用法: /adduser <email> [GB] [天数]")
	}

	email = parts[0]
	if !emailRegex.MatchString(email) {
		return "", 0, 0, fmt.Errorf("无效的邮箱格式: %s", email)
	}

	if len(parts) >= 2 {
		gb, parseErr := strconv.ParseFloat(parts[1], 64)
		if parseErr != nil {
			return "", 0, 0, fmt.Errorf("无效的流量限制数值: %s", parts[1])
		}
		if gb < 0 {
			return "", 0, 0, fmt.Errorf("流量限制不能为负数")
		}
		totalBytes = int64(gb * 1024 * 1024 * 1024)
	}

	if len(parts) >= 3 {
		days, parseErr := strconv.Atoi(parts[2])
		if parseErr != nil {
			return "", 0, 0, fmt.Errorf("无效的有效天数: %s", parts[2])
		}
		if days < 0 {
			return "", 0, 0, fmt.Errorf("有效天数不能为负数")
		}
		expireDays = days
	}

	return email, totalBytes, expireDays, nil
}
