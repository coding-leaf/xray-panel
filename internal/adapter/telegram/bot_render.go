package telegram

import (
	"fmt"
	"time"

	"panel/internal/domain"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// RenderStatusCard 渲染系统与核心状态卡片及操作按钮
func RenderStatusCard(metrics *domain.SystemMetrics, svcStatus domain.ServiceStatus, xrayVer string, updateTime time.Time) (string, tgbotapi.InlineKeyboardMarkup) {
	var (
		cpuUsage    float64
		memUsedGB   float64
		memTotalGB  float64
		memPct      float64
		diskUsedGB  float64
		diskTotalGB float64
		diskPct     float64
		netUpMB     float64
		netDownMB   float64
		uptimeHours uint64
	)
	if metrics != nil {
		cpuUsage = metrics.CPUUsagePercent
		memUsedGB = float64(metrics.MemoryUsedBytes) / (1024 * 1024 * 1024)
		memTotalGB = float64(metrics.MemoryTotalBytes) / (1024 * 1024 * 1024)
		memPct = metrics.MemoryUsagePct
		diskUsedGB = float64(metrics.DiskUsedBytes) / (1024 * 1024 * 1024)
		diskTotalGB = float64(metrics.DiskTotalBytes) / (1024 * 1024 * 1024)
		diskPct = metrics.DiskUsagePct
		netUpMB = float64(metrics.NetUpSpeedBps) / (1024 * 1024)
		netDownMB = float64(metrics.NetDownSpeedBps) / (1024 * 1024)
		uptimeHours = metrics.UptimeSeconds / 3600
	}

	activeStr := "🔴 已停止"
	if svcStatus.Active {
		activeStr = "🟢 正常运行"
	}

	timeStr := updateTime.Format("2006-01-02 15:04:05")

	text := fmt.Sprintf(
		"📊 <b>系统运行状态</b>\n\n"+
			"🖥️ <b>CPU:</b> %.1f%%\n"+
			"🧠 <b>内存:</b> %.2f GB / %.2f GB (%.1f%%)\n"+
			"💾 <b>磁盘:</b> %.2f GB / %.2f GB (%.1f%%)\n"+
			"⚡ <b>网络速率:</b> ⬆️ %.2f MB/s | ⬇️ %.2f MB/s\n"+
			"⏱️ <b>开机时长:</b> %d 小时\n\n"+
			"🚀 <b>Xray:</b> %s (%s)\n"+
			"🏷️ <b>版本:</b> <code>%s</code>\n"+
			"🕒 <b>更新时间:</b> %s",
		cpuUsage, memUsedGB, memTotalGB, memPct, diskUsedGB, diskTotalGB, diskPct,
		netUpMB, netDownMB, uptimeHours, activeStr, svcStatus.SubState, xrayVer, timeStr,
	)

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔄 刷新指标", "status:refresh"),
			tgbotapi.NewInlineKeyboardButtonData("⚡ 重启核心", "status:restart"),
		),
	)

	return text, keyboard
}

// RenderUserCard 渲染用户详情卡片及管理操作按钮
func RenderUserCard(user *domain.User, publicURL string) (string, tgbotapi.InlineKeyboardMarkup) {
	if user == nil {
		return "❌ 用户不存在", tgbotapi.InlineKeyboardMarkup{}
	}

	statusStr := "🟢 正常"
	if !user.Enabled {
		statusStr = "🔴 已禁用"
	} else if user.IsExpired() {
		statusStr = "⚠️ 已过期"
	} else if user.IsTrafficExceeded() {
		statusStr = "⚠️ 流量超额"
	}

	usedGB := float64(user.UpBytes+user.DownBytes) / (1024 * 1024 * 1024)
	totalStr := "无限制"
	if user.TotalBytes > 0 {
		totalStr = fmt.Sprintf("%.2f GB", float64(user.TotalBytes)/(1024*1024*1024))
	}

	expireStr := "永不过期"
	if user.ExpireTime > 0 {
		expireStr = time.UnixMilli(user.ExpireTime).Format("2006-01-02 15:04:05")
	}

	resetStr := "不重置"
	if user.ResetDay > 0 {
		resetStr = fmt.Sprintf("每月 %d 号", user.ResetDay)
	}

	text := fmt.Sprintf(
		"👤 <b>用户信息卡片</b>\n\n"+
			"📧 <b>邮箱:</b> <code>%s</code>\n"+
			"🔑 <b>UUID:</b> <code>%s</code>\n"+
			"🚦 <b>状态:</b> %s\n"+
			"📊 <b>流量配额:</b> %.2f GB / %s\n"+
			"⏳ <b>到期时间:</b> %s\n"+
			"🔄 <b>重置周期:</b> %s",
		user.Email, user.UUID, statusStr, usedGB, totalStr, expireStr, resetStr,
	)

	toggleText := "⛔ 禁用用户"
	if !user.Enabled {
		toggleText = "✅ 启用用户"
	}

	keyboard := tgbotapi.NewInlineKeyboardMarkup(
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData(toggleText, fmt.Sprintf("user:toggle:%d", user.ID)),
			tgbotapi.NewInlineKeyboardButtonData("🔄 重置流量", fmt.Sprintf("user:reset:%d", user.ID)),
		),
		tgbotapi.NewInlineKeyboardRow(
			tgbotapi.NewInlineKeyboardButtonData("🔗 获取订阅", fmt.Sprintf("user:sub:%d", user.ID)),
			tgbotapi.NewInlineKeyboardButtonData("🔄 刷新状态", fmt.Sprintf("user:refresh:%d", user.ID)),
		),
	)

	return text, keyboard
}
