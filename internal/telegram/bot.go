// Package telegram provides a single-chat Telegram Bot API client.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/config"
)

// critical alerts are delivered at once even in quiet mode: disk space, shadowban, studio/device
// ACTION_REQUIRED, QC failures, backup failures, API budget cap, prolonged collector outage, and missed digest.
var critical = []string{"disk", "shield:", "publisher:", "qc:", "device:", "backup", "budget", "collector", "digest"}

type Bot struct {
	quiet          bool
	token, base    string
	chat           int64
	allowedSenders map[int64]bool
	http           *http.Client
	mu             sync.Mutex
	sent           map[string]time.Time
	state          string
}

func New(token, chat string) *Bot {
	id, err := strconv.ParseInt(strings.TrimSpace(chat), 10, 64)
	if err != nil || id == 0 || strings.TrimSpace(token) == "" {
		return nil
	}
	return &Bot{token: token, base: "https://api.telegram.org", chat: id,
		http: &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		sent: make(map[string]time.Time), state: "налаштовано"}
}

// FromConfig applies quiet mode and sender allowlist. An invalid quiet setting keeps alerts on.
func FromConfig(c config.Config) *Bot {
	b := New(c.TelegramBotToken, c.TelegramChatID)
	if b != nil {
		d, _ := c.Digest()
		b.quiet = d.Quiet
		if raw, ok := c.LookupSecret("TELEGRAM_ALLOWED_USER_IDS"); ok && strings.TrimSpace(raw) != "" {
			b.SetAllowedSenders(parseSenderIDs(raw))
		}
	}
	return b
}

// SetAllowedSenders restricts command execution to explicit Telegram sender user IDs.
func (b *Bot) SetAllowedSenders(ids []int64) {
	if b == nil {
		return
	}
	allowed := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id > 0 {
			allowed[id] = true
		}
	}
	b.mu.Lock()
	b.allowedSenders = allowed
	b.mu.Unlock()
}

func parseSenderIDs(raw string) []int64 {
	var out []int64
	for _, part := range strings.Split(raw, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}
	return out
}

func (b *Bot) senderAllowed(senderID int64) bool {
	b.mu.Lock()
	allowed := b.allowedSenders
	b.mu.Unlock()
	if len(allowed) > 0 {
		return allowed[senderID]
	}
	// Private chat (positive chat ID): require sender_id == chat_id when no explicit allowlist is set.
	if b.chat > 0 {
		return senderID == b.chat
	}
	// Group chat without explicit allowlist: require a real user sender_id.
	return senderID > 0
}

// String prevents accidental disclosure when formatting the client in a log.
func (b *Bot) String() string { return "Telegram [redacted]" }

func (b *Bot) Status() string {
	if b == nil {
		return "вимкнено"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Never expose transport errors, request URLs, API descriptions or response bodies.
func (b *Bot) call(ctx context.Context, method string, payload any, result any) error {
	if method != "getUpdates" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return errors.New("Telegram: invalid request")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", b.base+"/bot"+b.token+"/"+method, bytes.NewReader(data))
	if err != nil {
		return errors.New("Telegram: invalid endpoint")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.http.Do(req)
	if err != nil {
		return errors.New("Telegram: network error")
	}
	defer res.Body.Close()
	var reply struct {
		OK     bool
		Result json.RawMessage
	}
	if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&reply) != nil || !reply.OK {
		return fmt.Errorf("Telegram %s: API error (HTTP %d)", method, res.StatusCode)
	}
	if result != nil && json.Unmarshal(reply.Result, result) != nil {
		return errors.New("Telegram: invalid response")
	}
	return nil
}

func (b *Bot) Check(ctx context.Context) error { return b.call(ctx, "getMe", map[string]string{}, nil) }

func (b *Bot) send(ctx context.Context, text, id string) error {
	text = strings.ReplaceAll(text, b.token, "[redacted]")
	if r := []rune(text); len(r) > 3900 {
		text = string(r[:3899]) + "…"
	}
	p := map[string]any{"chat_id": b.chat, "text": text}
	if id != "" && len(id) <= 56 {
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{{
			{"text": "Approve", "callback_data": "approve " + id}, {"text": "Reject", "callback_data": "reject " + id},
		}}}
	}
	return b.call(ctx, "sendMessage", p, nil)
}

// Send delivers one message and reports whether Telegram accepted it.
func (b *Bot) Send(ctx context.Context, text string) error {
	if b == nil {
		return errors.New("Telegram вимкнено")
	}
	return b.send(ctx, text, "")
}

// Notify coalesces repeated warnings. Failed sends can be retried after a short cooldown.
func (b *Bot) Notify(ctx context.Context, key, text, id string) {
	if b == nil || b.quiet && !slices.ContainsFunc(critical, func(prefix string) bool { return strings.HasPrefix(key, prefix) }) {
		return
	}
	now := time.Now()
	b.mu.Lock()
	for k, until := range b.sent {
		if now.After(until) {
			delete(b.sent, k)
		}
	}
	if _, ok := b.sent[key]; ok {
		b.mu.Unlock()
		return
	}
	b.sent[key] = now.Add(10 * time.Minute)
	b.mu.Unlock()
	if b.send(ctx, text, id) != nil {
		b.mu.Lock()
		b.sent[key] = now.Add(time.Minute)
		b.mu.Unlock()
	}
}

type sender struct {
	ID int64 `json:"id"`
}
type message struct {
	Chat struct{ ID int64 }
	From *sender `json:"from"`
	Text string
}
type update struct {
	ID       int64 `json:"update_id"`
	Message  *message
	Callback *struct {
		ID, Data string
		From     *sender `json:"from"`
		Message  *message
	} `json:"callback_query"`
}

type Handler func(context.Context, string, []string) string

func (b *Bot) handle(ctx context.Context, u update, fn Handler) {
	m := u.Message
	var senderID int64
	if m != nil && m.From != nil {
		senderID = m.From.ID
	}
	if cb := u.Callback; cb != nil {
		if cb.Message == nil || cb.Message.Chat.ID != b.chat {
			return
		}
		if cb.From == nil || !b.senderAllowed(cb.From.ID) {
			return
		}
		_ = b.call(ctx, "answerCallbackQuery", map[string]string{"callback_query_id": cb.ID}, nil)
		if !strings.HasPrefix(cb.Data, "approve ") && !strings.HasPrefix(cb.Data, "reject ") {
			return
		}
		m = cb.Message
		m.Text = "/" + cb.Data
		senderID = cb.From.ID
	}
	if m == nil || m.Chat.ID != b.chat || !b.senderAllowed(senderID) || !strings.HasPrefix(m.Text, "/") {
		return
	}
	parts := strings.Fields(m.Text)
	cmd, _, _ := strings.Cut(parts[0], "@")
	reply := fn(ctx, cmd, parts[1:])
	if reply != "" {
		_ = b.send(ctx, reply, "")
	}
}

func (b *Bot) Poll(ctx context.Context, fn Handler) {
	var offset int64
	for ctx.Err() == nil {
		var batch []update
		err := b.call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message", "callback_query"}}, &batch)
		b.mu.Lock()
		if err != nil {
			b.state = "помилка зв’язку"
		} else {
			b.state = "активний"
		}
		b.mu.Unlock()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		for _, u := range batch {
			if ctx.Err() != nil {
				return
			}
			if u.ID < offset {
				continue
			}
			b.handle(ctx, u, fn)
			offset = u.ID + 1
		}
	}
}
