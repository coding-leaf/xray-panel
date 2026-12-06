package telegram

import (
	"context"
	"log/slog"
	"net/http"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

var defaultFallbackHTTPClient = &http.Client{
	Timeout: defaultTelegramHTTPTimeout,
}

type contextAwareHTTPClient struct {
	base tgbotapi.HTTPClient
	ctx  context.Context
}

func (c *contextAwareHTTPClient) Do(req *http.Request) (*http.Response, error) {
	if c.ctx != nil {
		req = req.WithContext(c.ctx)
	}
	if c.base != nil {
		return c.base.Do(req)
	}
	return defaultFallbackHTTPClient.Do(req)
}

func (h *BotHandler) withBot(fn func(bot *tgbotapi.BotAPI)) {
	h.adapter.mu.RLock()
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()
	if bot == nil {
		return
	}
	fn(bot)
}

func (h *BotHandler) sendHTMLMessage(chatID int64, htmlText string, markup interface{}, warnMsg string) {
	h.withBot(func(bot *tgbotapi.BotAPI) {
		msg := tgbotapi.NewMessage(chatID, htmlText)
		msg.ParseMode = "HTML"
		if markup != nil {
			msg.ReplyMarkup = markup
		}
		if _, err := bot.Send(msg); err != nil {
			slog.Warn(warnMsg, slog.Int64("chat_id", chatID), slog.String("error", err.Error()))
		}
	})
}

func (h *BotHandler) sendMenuWithKeyboard(chatID int64, htmlText string) {
	keyboard := tgbotapi.NewReplyKeyboard(
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("📊 系统状态"),
			tgbotapi.NewKeyboardButton("📈 流量统计"),
		),
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("🔄 重启 Xray"),
			tgbotapi.NewKeyboardButton("❓ 帮助指引"),
		),
	)
	keyboard.ResizeKeyboard = true
	h.sendHTMLMessage(chatID, htmlText, keyboard, "Failed to send telegram menu keyboard message")
}

func (h *BotHandler) reply(chatID int64, htmlText string) {
	h.sendHTMLMessage(chatID, htmlText, nil, "Failed to send telegram reply message")
}

func (h *BotHandler) replyWithKeyboard(chatID int64, htmlText string, markup interface{}) {
	h.sendHTMLMessage(chatID, htmlText, markup, "Failed to send telegram keyboard reply message")
}

func (h *BotHandler) editMessage(chatID int64, messageID int, htmlText string, keyboard *tgbotapi.InlineKeyboardMarkup) {
	h.withBot(func(bot *tgbotapi.BotAPI) {
		edit := tgbotapi.NewEditMessageText(chatID, messageID, htmlText)
		edit.ParseMode = "HTML"
		if keyboard != nil {
			edit.ReplyMarkup = keyboard
		}
		if _, err := bot.Send(edit); err != nil {
			slog.Warn("Failed to edit telegram message", slog.Int64("chat_id", chatID), slog.Int("message_id", messageID), slog.String("error", err.Error()))
		}
	})
}
