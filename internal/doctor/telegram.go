package doctor

import (
	"context"
	"farms/internal/config"
	"farms/internal/telegram"
)

func checkTelegram(ctx context.Context, c config.Config) Check {
	if _, err := c.Telegram(); err != nil {
		return Check{Name: "telegram", Status: StatusWARN, Detail: err.Error()}
	}
	b := telegram.FromConfig(c)
	if b == nil {
		status := StatusSKIP
		if c.TelegramChatID != "" || c.TelegramBotToken != "" {
			status = StatusWARN
		}
		return Check{Name: "telegram", Status: status, Detail: "бот вимкнено: потрібні TELEGRAM_BOT_TOKEN та числовий TELEGRAM_CHAT_ID"}
	}
	if err := b.Check(ctx); err != nil {
		return Check{Name: "telegram", Status: StatusWARN, Detail: err.Error()}
	}
	return Check{Name: "telegram", Status: StatusOK, Detail: "getMe OK, chat ID налаштовано"}
}
