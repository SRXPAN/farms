package server

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/telegram"
)

// setRole changes one person of the list. None takes every command away at once: the bot reads the list before each one.
func (s *Server) setRole(cfg config.Config, id int64, role telegram.Role) error {
	set, err := cfg.Telegram()
	if err != nil {
		return err
	}
	people := slices.DeleteFunc(slices.Clone(set.People), func(p config.TelegramPerson) bool { return p.ID == id })
	if role != telegram.None {
		people = append(people, config.TelegramPerson{ID: id, Control: role == telegram.Control})
	}
	if err := config.Save(s.opts.EnvPath, map[string]string{"TELEGRAM_ALLOWED_USER_IDS": config.FormatTelegramPeople(people)}); err != nil {
		return err
	}
	s.applied([]string{"TELEGRAM_ALLOWED_USER_IDS"})
	return nil
}

// handleTelegramPeople changes the permission of a person who is already known: the owner of the chat or somebody linked.
func (s *Server) handleTelegramPeople(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID    int64         `json:"id"`
		Role  telegram.Role `json:"role"`
		Reset bool          `json:"reset"` // take the permission away from everybody, the way out of a damaged list
	}
	if err := decodeJSON(r, &body); err != nil || body.Role != telegram.None && body.Role != telegram.View && body.Role != telegram.Control {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний запит"))
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	cfg, ok := s.changeable(w, "TELEGRAM_ALLOWED_USER_IDS")
	if !ok {
		return
	}
	if body.Reset {
		if err := config.Save(s.opts.EnvPath, map[string]string{"TELEGRAM_ALLOWED_USER_IDS": ""}); err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		s.applied([]string{"TELEGRAM_ALLOWED_USER_IDS"})
		s.feed.add("info", "Telegram: команди вимкнено для всіх")
		s.writeTelegram(w, r)
		return
	}
	set, _ := cfg.Telegram()
	known := body.ID > 0 && (body.ID == chatOf(cfg) || slices.ContainsFunc(set.People, func(p config.TelegramPerson) bool { return p.ID == body.ID }))
	if !known {
		writeErr(w, http.StatusBadRequest, errors.New("спершу додайте цю людину за посиланням"))
		return
	}
	if err := s.setRole(cfg, body.ID, body.Role); err != nil {
		writeErr(w, http.StatusConflict, inWords(err))
		return
	}
	if body.Role == telegram.None && body.ID != chatOf(cfg) {
		names := s.telegramNames(r.Context())
		delete(names, body.ID)
		_ = s.note(r.Context(), telegramNames, names)
	}
	s.feed.add("info", "Telegram: змінено дозволи")
	s.writeTelegram(w, r)
}

// deliver sends one message the owner has just asked for and explains a refusal.
func (s *Server) deliver(w http.ResponseWriter, r *http.Request, what, text string) bool {
	if !s.bot.Ready() {
		writeErr(w, http.StatusBadRequest, errors.New("Telegram не підключено"))
		return false
	}
	if !s.telegramMu.TryLock() { // a second click while the first one is on its way
		writeErr(w, http.StatusConflict, errors.New("повідомлення вже надсилається"))
		return false
	}
	defer s.telegramMu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	err := s.bot.Send(ctx, text)
	account := ""
	if cfg, e := s.loadConfig(); e == nil {
		account = s.connection(ctx, cfg, "telegram").Account
	}
	if err == nil {
		s.remember(r.Context(), "telegram", connect.Result{Kind: connect.OK, Account: account, Detail: "Telegram приймає повідомлення"})
		s.feed.add("info", what+": Telegram прийняв")
		return true
	}
	kind := telegram.KindOf(err)
	s.feed.add("warn", what+": "+err.Error())
	// The card should not keep saying "works" when the key or the chat is refused.
	if card, bad := map[telegram.FaultKind]connect.Kind{telegram.BadToken: connect.BadKey, telegram.Blocked: connect.Setting, telegram.NoChat: connect.Setting}[kind]; bad {
		s.remember(r.Context(), "telegram", connect.Result{Kind: card, Account: account, Detail: err.Error()})
	}
	writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error(), "kind": kind})
	return false
}

func (s *Server) handleTelegramTest(w http.ResponseWriter, r *http.Request) {
	if !s.deliver(w, r, "Telegram тест", "Frankenstein · перевірка зв’язку. Якщо ви бачите це повідомлення, поверніться до комп’ютера й натисніть «Так, отримав».") {
		return
	}
	_ = s.note(r.Context(), telegramTest, testState{At: db.FormatTime(time.Now().UTC())})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Telegram прийняв повідомлення"})
}

// handleTelegramReceived writes down the word of the person. The program never answers this question itself.
func (s *Server) handleTelegramReceived(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Received *bool `json:"received"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Received == nil {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний запит"))
		return
	}
	var test testState
	if !s.recall(r.Context(), telegramTest, &test) || test.At == "" {
		writeErr(w, http.StatusConflict, errors.New("спершу надішліть тестове повідомлення"))
		return
	}
	test.Received = body.Received
	if err := s.note(r.Context(), telegramTest, test); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.writeTelegram(w, r)
}

// handleTelegramDigest sends the report now. The daily one still comes at its hour.
func (s *Server) handleTelegramDigest(w http.ResponseWriter, r *http.Request) {
	text, err := s.digestText(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if s.deliver(w, r, "Telegram звіт", text) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "Telegram прийняв звіт"})
	}
}
