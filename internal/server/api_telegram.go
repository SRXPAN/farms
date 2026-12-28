package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/connect"
	"farms/internal/db"
	"farms/internal/digest"
	"farms/internal/events"
	"farms/internal/qr"
	"farms/internal/telegram"
)

const (
	telegramNames = "telegram:names" // how the linked people call themselves, only for the window
	telegramTest  = "telegram:test"
)

var botToken = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)

func (s *Server) telegramRoutes() {
	s.mux.HandleFunc("GET /api/telegram", s.handleTelegram)
	s.mux.HandleFunc("POST /api/telegram/link", s.handleTelegramLink)
	s.mux.HandleFunc("POST /api/telegram/link/confirm", s.handleTelegramConfirm)
	s.mux.HandleFunc("POST /api/telegram/link/renew", s.handleTelegramRenew)
	s.mux.HandleFunc("POST /api/telegram/link/cancel", s.handleTelegramCancel)
	s.mux.HandleFunc("POST /api/telegram/people", s.handleTelegramPeople)
	s.mux.HandleFunc("POST /api/telegram/received", s.handleTelegramReceived)
	s.mux.HandleFunc("POST /api/telegram/digest", s.handleTelegramDigest)
	s.mux.HandleFunc("POST /api/maintenance/telegram/test", s.handleTelegramTest)
}

type telegramPerson struct {
	ID    int64         `json:"id"`
	Name  string        `json:"name"`
	Role  telegram.Role `json:"role"` // "" only receives messages
	Owner bool          `json:"owner"`
}

// testState tells the answer of Telegram and the word of the person apart: an accepted message may still be unseen.
type testState struct {
	At       string `json:"at"`
	Received *bool  `json:"received"` // nil while the person has not answered
}

type linkState struct {
	telegram.LinkView
	QR []string `json:"qr,omitempty"` // rows of 0 and 1. The code holds the link, never the key of the bot
}

type telegramView struct {
	Connection  connectionView      `json:"connection"`
	State       telegram.State      `json:"state"`
	Chat        string              `json:"chat"` // private | group | ""
	Fixed       bool                `json:"fixed"`
	People      []telegramPerson    `json:"people"`
	PeopleError string              `json:"people_error,omitempty"`
	Commands    map[string][]string `json:"commands"`
	Link        *linkState          `json:"link"`
	Test        *testState          `json:"test"`
	Quiet       bool                `json:"quiet"`
	Muted       []string            `json:"muted"`
	Digest      digestView          `json:"digest"`
}

type digestView struct {
	Enabled bool        `json:"enabled"`
	Hour    int         `json:"hour"`
	Zone    string      `json:"zone"` // "" is the time of this computer
	Next    string      `json:"next,omitempty"`
	Last    *digest.Try `json:"last"`
}

func (s *Server) telegramView(ctx context.Context) (telegramView, error) {
	cfg, err := s.loadConfig()
	if err != nil {
		return telegramView{}, err
	}
	set, setErr := cfg.Telegram()
	d, _ := cfg.Digest()
	v := telegramView{Connection: s.connection(ctx, cfg, "telegram"), State: s.bot.State(), Quiet: d.Quiet, Muted: append([]string{}, set.Muted...),
		Fixed:  config.FixedByProcess("TELEGRAM_BOT_TOKEN") || config.FixedByProcess("TELEGRAM_CHAT_ID"),
		People: []telegramPerson{}, Commands: map[string][]string{"view": telegramViews, "control": telegramChanges},
		Digest: digestView{Enabled: d.Enabled, Hour: d.Hour, Zone: d.Zone}}
	if setErr != nil {
		v.PeopleError = inWords(setErr).Error()
	}
	names, chat := s.telegramNames(ctx), chatOf(cfg)
	switch {
	case chat > 0:
		v.Chat = "private"
		v.People = append(v.People, telegramPerson{ID: chat, Name: names[chat], Owner: true})
	case chat < 0:
		v.Chat = "group"
	}
	for _, p := range set.People {
		role := telegram.View
		if p.Control {
			role = telegram.Control
		}
		if i := slices.IndexFunc(v.People, func(o telegramPerson) bool { return o.ID == p.ID }); i >= 0 {
			v.People[i].Role = role
			continue
		}
		v.People = append(v.People, telegramPerson{ID: p.ID, Name: names[p.ID], Role: role})
	}
	if l, ok := s.bot.Link(); ok {
		v.Link = &linkState{LinkView: l}
		if l.URL != "" {
			v.Link.QR = qrRows(l.URL)
		}
	}
	var test testState
	if s.recall(ctx, telegramTest, &test) && test.At != "" {
		v.Test = &test
	}
	if last := digest.LastTry(ctx, s.opts.Store); last.Day != "" {
		v.Digest.Last = &last
	}
	if _, wanted := s.digest.Live(); wanted {
		if next, err := s.digest.Next(ctx); err == nil {
			v.Digest.Next = db.FormatTime(next)
		}
	}
	return v, nil
}

func qrRows(text string) []string {
	m, err := qr.Encode(text)
	if err != nil {
		return nil // the link itself is always shown next to it
	}
	rows := make([]string, len(m))
	for i, row := range m {
		line := make([]byte, len(row))
		for j, dark := range row {
			line[j] = '0'
			if dark {
				line[j] = '1'
			}
		}
		rows[i] = string(line)
	}
	return rows
}

func chatOf(cfg config.Config) int64 {
	id, _ := strconv.ParseInt(cfg.TelegramChatID, 10, 64)
	return id
}

func (s *Server) recall(ctx context.Context, key string, out any) bool {
	raw, ok, err := s.opts.Store.GetRuntimeState(ctx, key)
	return err == nil && ok && json.Unmarshal([]byte(raw), out) == nil
}

func (s *Server) note(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return s.opts.Store.SetRuntimeState(context.WithoutCancel(ctx), key, string(raw), time.Now())
}

func (s *Server) telegramNames(ctx context.Context) map[int64]string {
	names := map[int64]string{}
	s.recall(ctx, telegramNames, &names)
	return names
}

// forgetTelegram drops what belonged to the removed connection. The number of the last message stays: the same bot may
// come back, and its old commands must not run again.
func (s *Server) forgetTelegram(ctx context.Context) {
	s.bot.CancelLink()
	_ = s.note(ctx, telegramNames, map[int64]string{})
	_ = s.note(ctx, telegramTest, testState{})
}

func (s *Server) writeTelegram(w http.ResponseWriter, r *http.Request) {
	v, err := s.telegramView(r.Context())
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleTelegram(w http.ResponseWriter, r *http.Request) { s.writeTelegram(w, r) }

// changeable loads the settings for a change and refuses when something else holds them.
func (s *Server) changeable(w http.ResponseWriter, keys ...string) (config.Config, bool) {
	cfg, err := s.loadConfig()
	if err == nil {
		err = cfg.VaultError()
	}
	if err == nil && slices.ContainsFunc(keys, config.FixedByProcess) {
		err = config.ErrFixedByProcess
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return cfg, false
	}
	return cfg, true
}

// handleTelegramLink checks the key of a bot and gives a one-time link for a person. The key of another bot is kept in
// memory until the account is confirmed, so the present connection works on until then.
func (s *Server) handleTelegramLink(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"` // empty: the connected bot
		Guest bool   `json:"guest"` // one more person instead of the owner
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	token := strings.TrimSpace(body.Token)
	if botToken.MatchString(token) { // the name of a bot typed here by mistake is not a secret
		events.Protect(token)
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	cfg, ok := s.changeable(w, "TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID")
	if !ok {
		return
	}
	entered := token != "" && token != cfg.TelegramBotToken
	if token == "" || body.Guest {
		token, entered = cfg.TelegramBotToken, false
	}
	switch {
	case token == "" || body.Guest && !connected(cfg, "telegram"):
		writeErr(w, http.StatusBadRequest, errors.New("спершу підключіть бота"))
		return
	case !botToken.MatchString(token):
		writeErr(w, http.StatusBadRequest, errors.New("це не схоже на ключ бота. Скопіюйте з повідомлення BotFather увесь рядок із двокрапкою"))
		return
	}
	bot, got := s.prober.TelegramBot(r.Context(), cfg, token)
	if !got.Works() {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": got.Detail, "kind": got.Kind, "kept": connected(cfg, "telegram")})
		return
	}
	// A new key of the same bot changes nothing for the people who already talk to it.
	if entered && connected(cfg, "telegram") && strings.HasPrefix(cfg.TelegramBotToken, strconv.FormatInt(bot.ID, 10)+":") {
		next, err := cfg.With(map[string]string{"TELEGRAM_BOT_TOKEN": token})
		if err == nil {
			if got = s.prober.Services()["telegram"](r.Context(), next); got.Works() {
				err = config.Save(s.opts.EnvPath, map[string]string{"TELEGRAM_BOT_TOKEN": token})
			}
		}
		if err != nil {
			writeErr(w, http.StatusConflict, err)
			return
		}
		if got.Works() {
			s.remember(r.Context(), "telegram", got)
			s.applied([]string{"TELEGRAM_BOT_TOKEN"})
			s.feed.add("info", "Telegram: ключ бота замінено")
			s.writeTelegram(w, r)
			return
		}
	}
	s.bot.StartLink(token, bot, body.Guest)
	s.writeTelegram(w, r)
}

func (s *Server) handleTelegramRenew(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.bot.RenewLink(body.ID); err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.writeTelegram(w, r)
}

func (s *Server) handleTelegramCancel(w http.ResponseWriter, r *http.Request) {
	s.bot.CancelLink()
	s.writeTelegram(w, r)
}

// handleTelegramConfirm saves the account that opened the link. The window sends only the number of the link: the account
// and the bot come from the memory of the program.
func (s *Server) handleTelegramConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string        `json:"id"`
		Role telegram.Role `json:"role"` // for one more person; the owner of the chat always starts with messages only
	}
	if err := decodeJSON(r, &body); err != nil || body.Role != telegram.None && body.Role != telegram.View && body.Role != telegram.Control {
		writeErr(w, http.StatusBadRequest, errors.New("некоректний запит"))
		return
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	cfg, ok := s.changeable(w, "TELEGRAM_BOT_TOKEN", "TELEGRAM_CHAT_ID", "TELEGRAM_ALLOWED_USER_IDS")
	if !ok {
		return
	}
	err := s.bot.Confirm(body.ID, func(token string, bot telegram.Identity, who telegram.Account, guest bool) error {
		names := s.telegramNames(r.Context())
		label := who.Name
		if who.Username != "" {
			label = strings.TrimSpace(label + " @" + who.Username)
		}
		if guest {
			if token != cfg.TelegramBotToken {
				return errors.New("бота змінено, створіть нове посилання")
			}
			names[who.ID] = label
			if err := s.setRole(cfg, who.ID, map[bool]telegram.Role{true: telegram.Control, false: telegram.View}[body.Role == telegram.Control]); err != nil {
				return err
			}
			s.feed.add("info", "Telegram: додано людину")
			return s.note(r.Context(), telegramNames, names)
		}
		changes := map[string]string{"TELEGRAM_BOT_TOKEN": token, "TELEGRAM_CHAT_ID": strconv.FormatInt(who.ID, 10)}
		if chatOf(cfg) != who.ID { // the people of the previous owner lose their access
			changes["TELEGRAM_ALLOWED_USER_IDS"] = ""
			names = map[int64]string{}
		}
		if err := config.Save(s.opts.EnvPath, changes); err != nil {
			return err
		}
		names[who.ID] = label
		_ = s.note(r.Context(), telegramNames, names)
		_ = s.note(r.Context(), telegramTest, testState{})
		s.remember(r.Context(), "telegram", connect.Result{Kind: connect.OK, Account: "@" + bot.Username, Detail: "Бот @" + bot.Username + " надсилає повідомлення вам"})
		s.applied(sortedKeys(changes))
		s.feed.add("info", "Підключення змінено: Telegram")
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err)
		return
	}
	s.writeTelegram(w, r)
}
