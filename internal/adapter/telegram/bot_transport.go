package telegram

import (
	"context"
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

func (h *BotHandler) sendMenuWithKeyboard(chatID int64, htmlText string) {
	h.adapter.mu.RLock()
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	msg := tgbotapi.NewMessage(chatID, htmlText)
	msg.ParseMode = "HTML"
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
	msg.ReplyMarkup = keyboard
	_, _ = bot.Send(msg)
}

func (h *BotHandler) reply(chatID int64, htmlText string) {
	h.adapter.mu.RLock()
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	msg := tgbotapi.NewMessage(chatID, htmlText)
	msg.ParseMode = "HTML"
	_, _ = bot.Send(msg)
}

func (h *BotHandler) replyWithKeyboard(chatID int64, htmlText string, markup interface{}) {
	h.adapter.mu.RLock()
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	msg := tgbotapi.NewMessage(chatID, htmlText)
	msg.ParseMode = "HTML"
	msg.ReplyMarkup = markup
	_, _ = bot.Send(msg)
}

func (h *BotHandler) editMessage(chatID int64, messageID int, htmlText string, keyboard *tgbotapi.InlineKeyboardMarkup) {
	h.adapter.mu.RLock()
	bot := h.adapter.bot
	h.adapter.mu.RUnlock()

	if bot == nil {
		return
	}

	edit := tgbotapi.NewEditMessageText(chatID, messageID, htmlText)
	edit.ParseMode = "HTML"
	if keyboard != nil {
		edit.ReplyMarkup = keyboard
	}
	_, _ = bot.Send(edit)
}
