package telegram

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"panel/internal/domain"
	"panel/internal/pkg/logger"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

const (
	defaultTelegramHTTPTimeout     = 45 * time.Second
	defaultTelegramNotifyTimeout   = 10 * time.Second
	defaultTelegramDocumentTimeout = 60 * time.Second
	telegramMaxDocumentBytes       = 50 * 1024 * 1024
)

type BotAdapter struct {
	mu          sync.RWMutex
	botToken    string
	adminChatID int64
	bot         *tgbotapi.BotAPI
	apiEndpoint string
	ReloadChan  chan struct{}
}

func NewBotAdapter(botToken string, adminChatID int64) *BotAdapter {
	return &BotAdapter{
		botToken:    botToken,
		adminChatID: adminChatID,
		ReloadChan:  make(chan struct{}, 1),
	}
}

func newTelegramBotAPI(token, endpoint string) (*tgbotapi.BotAPI, error) {
	if endpoint == "" {
		endpoint = tgbotapi.APIEndpoint
	}
	client := &http.Client{
		Timeout: defaultTelegramHTTPTimeout,
	}
	return tgbotapi.NewBotAPIWithClient(token, endpoint, client)
}

func (b *BotAdapter) Init() error {
	b.mu.RLock()
	token := b.botToken
	endpoint := b.apiEndpoint
	b.mu.RUnlock()

	if token == "" {
		return nil
	}
	bot, err := newTelegramBotAPI(token, endpoint)
	if err != nil {
		return fmt.Errorf("init telegram bot failed: %w", err)
	}
	b.mu.Lock()
	b.bot = bot
	b.mu.Unlock()
	slog.Info("Telegram bot initialized", slog.String("username", bot.Self.UserName))
	return nil
}

// SetBotForTest injects a custom BotAPI instance for unit testing.
func (b *BotAdapter) SetBotForTest(bot *tgbotapi.BotAPI) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bot = bot
}

// SetAPIEndpointForTest overrides the Telegram Bot API endpoint for unit testing.
func (b *BotAdapter) SetAPIEndpointForTest(endpoint string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.apiEndpoint = endpoint
}

// GetBotForTest returns the underlying BotAPI instance for unit testing.
func (b *BotAdapter) GetBotForTest() *tgbotapi.BotAPI {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.bot
}

func (b *BotAdapter) UpdateConfig(botToken string, adminChatID int64) error {
	b.mu.Lock()
	b.botToken = botToken
	b.adminChatID = adminChatID
	endpoint := b.apiEndpoint

	if botToken == "" {
		b.bot = nil
		b.mu.Unlock()
		select {
		case b.ReloadChan <- struct{}{}:
		default:
		}
		return nil
	}

	bot, err := newTelegramBotAPI(botToken, endpoint)
	if err != nil {
		b.mu.Unlock()
		return err
	}
	b.bot = bot
	b.mu.Unlock()

	select {
	case b.ReloadChan <- struct{}{}:
	default:
	}

	slog.Info("Telegram bot config updated and reloaded", slog.String("username", bot.Self.UserName))
	return nil
}

// IsConfigured reports whether the Telegram bot client is initialized and an admin chat ID is set.
func (b *BotAdapter) IsConfigured() bool {
	if b == nil {
		return false
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.bot != nil && b.adminChatID != 0
}

func (b *BotAdapter) SendDocument(ctx context.Context, fileName string, data []byte, caption string) error {
	if b == nil {
		return domain.ErrTelegramNotConfigured
	}
	b.mu.RLock()
	bot := b.bot
	chatID := b.adminChatID
	b.mu.RUnlock()

	if bot == nil || chatID == 0 {
		return domain.ErrTelegramNotConfigured
	}
	if len(data) == 0 {
		return fmt.Errorf("%w: backup document is empty", domain.ErrBackupInvalid)
	}
	if len(data) > telegramMaxDocumentBytes {
		return fmt.Errorf("%w: document size %d exceeds Telegram 50MB limit", domain.ErrBackupTooLarge, len(data))
	}

	name := strings.TrimSpace(fileName)
	if name == "" {
		name = "xray-panel-backup.db.gz"
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sendCtx, cancel := context.WithTimeout(ctx, defaultTelegramDocumentTimeout)
	defer cancel()

	// 浅拷贝 BotAPI 与 HTTPClient 以挂载 60s 上传超时，既防阻塞又不与长轮询产生竞态
	baseClient := bot.Client
	if httpClient, ok := bot.Client.(*http.Client); ok && httpClient != nil {
		uploadClient := *httpClient
		uploadClient.Timeout = defaultTelegramDocumentTimeout
		baseClient = &uploadClient
	}
	sendBot := *bot
	sendBot.Client = &contextAwareHTTPClient{
		base: baseClient,
		ctx:  sendCtx,
	}

	doc := tgbotapi.NewDocument(chatID, tgbotapi.FileBytes{
		Name:  name,
		Bytes: data,
	})
	doc.Caption = html.EscapeString(caption)
	doc.ParseMode = "HTML"

	_, err := sendBot.Send(doc)
	if err != nil {
		logger.FromContext(ctx).Error("Failed to send telegram document",
			slog.String("file", name),
			slog.String("error", err.Error()),
		)
		return err
	}
	return nil
}

func (b *BotAdapter) SendMessage(ctx context.Context, text string) error {
	b.mu.RLock()
	bot := b.bot
	chatID := b.adminChatID
	b.mu.RUnlock()

	if bot == nil || chatID == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	sendCtx, cancel := context.WithTimeout(ctx, defaultTelegramNotifyTimeout)
	defer cancel()

	// 浅拷贝 BotAPI 以挂载带 10s 短超时的 contextAwareHTTPClient，既防阻塞又不与长轮询产生竞态
	sendBot := *bot
	sendBot.Client = &contextAwareHTTPClient{
		base: bot.Client,
		ctx:  sendCtx,
	}

	msg := tgbotapi.NewMessage(chatID, text)
	msg.ParseMode = "HTML"
	_, err := sendBot.Send(msg)
	if err != nil {
		logger.FromContext(ctx).Error("Failed to send telegram message", slog.String("error", err.Error()))
		return err
	}
	return nil
}

func (b *BotAdapter) SendTrafficAlert(ctx context.Context, alert domain.TrafficAlert) error {
	text := fmt.Sprintf(
		"⚠️ <b>用户流量预警</b>\n\n"+
			"👤 <b>用户:</b> <code>%s</code>\n"+
			"📊 <b>已用:</b> %.2f GB / %.2f GB (%.1f%%)\n"+
			"⏰ <b>时间:</b> 实时告警",
		alert.Email,
		float64(alert.UsedBytes)/(1024*1024*1024),
		float64(alert.TotalBytes)/(1024*1024*1024),
		alert.UsageRatio*100,
	)
	return b.SendMessage(ctx, text)
}

func (b *BotAdapter) SendSystemAlert(ctx context.Context, alert domain.SystemAlert) error {
	text := fmt.Sprintf(
		"🚨 <b>系统负载告警</b>\n\n"+
			"🏷️ <b>指标:</b> %s\n"+
			"📈 <b>当前值:</b> %.1f%% (阈值: %.1f%%)\n"+
			"📝 <b>描述:</b> %s\n"+
			"⏰ <b>时间:</b> 实时告警",
		alert.Metric,
		alert.CurrentVal,
		alert.Threshold,
		alert.Description,
	)
	return b.SendMessage(ctx, text)
}

func (b *BotAdapter) SendServiceStatusAlert(ctx context.Context, status domain.ServiceStatus) error {
	state := "🟢 运行中"
	if !status.Active {
		state = "🔴 已停止/异常"
	}
	text := fmt.Sprintf(
		"🔔 <b>Xray 核心服务状态变更</b>\n\n"+
			"📊 <b>状态:</b> %s (%s)\n"+
			"🆔 <b>PID:</b> %d\n"+
			"⏱️ <b>运行时间:</b> %s\n"+
			"⏰ <b>时间:</b> 实时通知",
		state,
		status.SubState,
		status.PID,
		status.Uptime,
	)
	return b.SendMessage(ctx, text)
}

func (b *BotAdapter) SendCertAlert(ctx context.Context, alert domain.CertAlert) error {
	text := fmt.Sprintf(
		"🔐 <b>TLS 证书过期提醒</b>\n\n"+
			"📁 <b>域名/证书:</b> <code>%s</code>\n"+
			"⏳ <b>剩余天数:</b> %d 天\n"+
			"⏰ <b>到期时间:</b> %s\n"+
			"📄 <b>路径:</b> <code>%s</code>",
		alert.DomainName,
		alert.DaysLeft,
		alert.NotAfter,
		alert.Path,
	)
	return b.SendMessage(ctx, text)
}

func (b *BotAdapter) SendIPLimitAlert(ctx context.Context, alert domain.IPLimitAlert) error {
	title := "⚠️ <b>用户并发 IP 超限告警</b>"
	actionText := "仅告警（未自动限流）"
	if alert.AutoSuspended {
		title = "🚫 <b>用户并发 IP 超限 · 已临时限流</b>"
		actionText = fmt.Sprintf("已临时限流 %d 分钟（到期自动恢复）", alert.SuspendMinutes)
	}

	escapedIPs := make([]string, 0, len(alert.OnlineIPs))
	for i, ip := range alert.OnlineIPs {
		if i >= 10 {
			escapedIPs = append(escapedIPs, fmt.Sprintf("... 等共 %d 个 IP", alert.OnlineIPCount))
			break
		}
		escapedIPs = append(escapedIPs, html.EscapeString(ip))
	}
	ipList := "-"
	if len(escapedIPs) > 0 {
		ipList = strings.Join(escapedIPs, ", ")
	}

	text := fmt.Sprintf(
		"%s\n\n"+
			"👤 <b>用户:</b> <code>%s</code>\n"+
			"🌐 <b>在线 IP 数:</b> %d / 上限 %d\n"+
			"📡 <b>活跃 IP:</b> <code>%s</code>\n"+
			"🛡️ <b>处置动作:</b> %s",
		title,
		html.EscapeString(alert.Email),
		alert.OnlineIPCount,
		alert.IPLimit,
		ipList,
		html.EscapeString(actionText),
	)
	return b.SendMessage(ctx, text)
}

func (b *BotAdapter) SendIPLimitRecovered(ctx context.Context, email string) error {
	text := fmt.Sprintf(
		"🟢 <b>用户 IP 限流冷却已结束</b>\n\n"+
			"👤 <b>用户:</b> <code>%s</code>\n"+
			"✅ <b>状态:</b> 已自动恢复节点访问权限",
		html.EscapeString(email),
	)
	return b.SendMessage(ctx, text)
}
