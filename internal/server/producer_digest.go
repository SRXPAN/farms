package server

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/telegram"
)

const weeklyKey = "producer:weekly"

type weeklyConsent struct{ Brand, Recipient string }

func weeklyRecipient(c config.Config, test testState) string {
	set, err := c.Telegram()
	if err != nil || chatOf(c) <= 0 || c.TelegramBotToken == "" || test.At == "" || test.Received == nil || !*test.Received {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(c.TelegramChatID+"\n"+c.TelegramBotToken+"\n"+set.API+"\n"+test.At)))
}
func weeklyDue(cfg config.Config, now time.Time) bool {
	d, err := cfg.Digest()
	if err != nil || !d.Enabled || d.Quiet {
		return false
	}
	settings, err := cfg.Telegram()
	if err != nil || slices.Contains(settings.Muted, "autopilot") {
		return false
	}
	return d.Now(now).Hour() >= d.Hour
}

func (s *Server) producerDigest(w http.ResponseWriter, r *http.Request) {
	brand := r.PathValue("id")
	if !models.IsValidSafeID(brand) {
		invalid(w)
		return
	}
	s.telegramMu.Lock()
	defer s.telegramMu.Unlock()
	cfg, err := s.loadConfig()
	if err != nil {
		writeErr(w, 400, errors.New("Перевірте налаштування Telegram."))
		return
	}
	var test testState
	var sub weeklyConsent
	s.recall(r.Context(), telegramTest, &test)
	s.recall(r.Context(), weeklyKey, &sub)
	recipient := weeklyRecipient(cfg, test)
	if r.Method == http.MethodPut {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if decodeJSON(r, &in) != nil || in.Enabled == nil {
			invalid(w)
			return
		}
		if *in.Enabled {
			if recipient == "" {
				writeErr(w, 409, errors.New("Спершу підтвердьте отримання тесту в особистому чаті."))
				return
			}
			if _, err = s.opts.Store.GetBrandByID(r.Context(), brand); err != nil {
				invalid(w)
				return
			}
			if sub.Brand != "" && sub.Brand != brand && sub.Recipient == recipient {
				writeErr(w, 409, errors.New("Спершу від’єднайте тижневий звіт іншого бренду."))
				return
			}
			sub = weeklyConsent{brand, recipient}
		} else if sub.Brand == brand {
			sub = weeklyConsent{}
		}
		if err = s.note(r.Context(), weeklyKey, sub); err != nil {
			writeErr(w, 500, err)
			return
		}
	}
	writeJSON(w, 200, map[string]bool{"ready": recipient != "", "enabled": recipient != "" && sub.Brand == brand && sub.Recipient == recipient})
}

func claimWeekly(ctx context.Context, s *db.Store, brand, start string, now time.Time) (bool, error) {
	if _, exists, err := s.GetRuntimeState(ctx, weeklyKey+":"+brand+":"+start); err != nil || exists {
		return false, err
	}
	var ok bool
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, "INSERT INTO runtime_state(key,value,updated_at) VALUES(?,'attempt',?) ON CONFLICT(key) DO NOTHING", weeklyKey+":"+brand+":"+start, db.FormatTime(now))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		ok = n == 1
		return err
	})
	return ok, err
}

// One attempt per brand and completed local week, even on an ambiguous send.
// Pin the bot to the same config snapshot that passed the consent check.
func (s *Server) weeklyTick(link string) func(context.Context, time.Time) {
	return func(ctx context.Context, now time.Time) {
		var sub weeklyConsent
		if !s.recall(ctx, weeklyKey, &sub) || sub.Brand == "" {
			return
		}
		s.telegramMu.Lock()
		defer s.telegramMu.Unlock()
		var test testState
		if !s.recall(ctx, weeklyKey, &sub) || sub.Brand == "" || !s.recall(ctx, telegramTest, &test) {
			return
		}
		cfg, err := s.loadConfig()
		if err != nil || !weeklyDue(cfg, now) || sub.Recipient == "" || weeklyRecipient(cfg, test) != sub.Recipient {
			return
		}
		bot := telegram.FromConfig(cfg)
		if bot == nil {
			return
		}
		pilot, err := s.opts.Store.ProducerPilot(ctx, sub.Brand, now)
		if err != nil || pilot.Mode != "manual" {
			return
		}
		week := pilot.Week
		if ok, err := claimWeekly(ctx, s.opts.Store, sub.Brand, week.Start, now); err != nil || !ok {
			return
		}
		msg := fmt.Sprintf("Франк · %s — %s\nПлан %d · схвалено %d · вийшло %d\nВиміри %d/%d · API %.4f USD · без ціни %d\n%s\nНа цьому ПК відкрийте Аналітику → План на тиждень → Тижневий звіт\n%s", week.Start, week.End, week.Planned, week.Accepted, week.Delivered, week.Measured, week.Posted, float64(week.CostMicro)/1e6, week.Unknown, week.Suggestion, link)
		if err = bot.Send(ctx, msg); err != nil {
			s.feed.add("warn", "Доставку тижневого звіту не підтверджено. Перегляньте його в Аналітиці.")
		}
	}
}
