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

var errOff = errors.New("Telegram вимкнено")

type Bot struct {
	base  string
	http  *http.Client
	load  func() (config.Config, error) // nil for a bot with fixed credentials
	mu    sync.Mutex
	at    access
	sent  map[string]time.Time
	state string
	stop  context.CancelFunc // ends the current long poll, see Refresh
}

// access is what a request needs. An empty token means the bot is off.
type access struct {
	token   string
	chat    int64
	quiet   bool
	allowed map[int64]bool
}

func newBot() *Bot {
	return &Bot{base: "https://api.telegram.org",
		http: &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		sent: make(map[string]time.Time), state: "налаштовано"}
}

func New(token, chat string) *Bot {
	id, err := strconv.ParseInt(strings.TrimSpace(chat), 10, 64)
	if err != nil || id == 0 || strings.TrimSpace(token) == "" {
		return nil
	}
	b := newBot()
	b.at = access{token: token, chat: id}
	return b
}

// Live returns a bot that reads its settings before every request: connecting, replacing and disconnecting it in the
// window needs no restart. While it is not connected, it silently sends nothing.
func Live(load func() (config.Config, error)) *Bot {
	b := newBot()
	b.load = load
	return b
}

// At points the bot to another Bot API server, such as a local one. Call it before the first request.
func (b *Bot) At(base string) { b.base = strings.TrimRight(base, "/") }

func (b *Bot) now() access {
	if b.load == nil {
		b.mu.Lock()
		defer b.mu.Unlock()
		return b.at
	}
	var at access
	if c, err := b.load(); err == nil {
		if fixed := FromConfig(c); fixed != nil {
			at = fixed.at
		}
	}
	b.mu.Lock()
	b.at = at
	b.mu.Unlock()
	return at
}

// Ready reports whether the bot has a token and a chat.
func (b *Bot) Ready() bool { return b != nil && b.now().token != "" }

// Refresh ends the request that waits for messages, so an old token is not used even for the rest of that wait.
func (b *Bot) Refresh() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		b.stop()
	}
}

// FromConfig applies quiet mode and sender allowlist. An invalid quiet setting keeps alerts on.
func FromConfig(c config.Config) *Bot {
	b := New(c.TelegramBotToken, c.TelegramChatID)
	if b != nil {
		d, _ := c.Digest()
		b.at.quiet = d.Quiet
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
	b.at.allowed = allowed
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

func (a access) senderAllowed(senderID int64) bool {
	if len(a.allowed) > 0 {
		return a.allowed[senderID]
	}
	// Private chat (positive chat ID): require sender_id == chat_id when no explicit allowlist is set.
	if a.chat > 0 {
		return senderID == a.chat
	}
	// Group chat without explicit allowlist: require a real user sender_id.
	return senderID > 0
}

// String prevents accidental disclosure when formatting the client in a log.
func (b *Bot) String() string { return "Telegram [redacted]" }

func (b *Bot) Status() string {
	if !b.Ready() {
		return "вимкнено"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Never expose transport errors, request URLs, API descriptions or response bodies.
func (b *Bot) call(ctx context.Context, method string, payload any, result any) error {
	return b.callAs(ctx, b.now(), method, payload, result)
}

func (b *Bot) callAs(ctx context.Context, at access, method string, payload any, result any) error {
	if at.token == "" {
		return errOff
	}
	if method != "getUpdates" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return errors.New("Telegram: invalid request")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", b.base+"/bot"+at.token+"/"+method, bytes.NewReader(data))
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
	at := b.now()
	if at.token == "" {
		return errOff
	}
	text = strings.ReplaceAll(text, at.token, "[redacted]")
	if r := []rune(text); len(r) > 3900 {
		text = string(r[:3899]) + "…"
	}
	p := map[string]any{"chat_id": at.chat, "text": text}
	if id != "" && len(id) <= 56 {
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]map[string]string{{
			{"text": "Approve", "callback_data": "approve " + id}, {"text": "Reject", "callback_data": "reject " + id},
		}}}
	}
	return b.callAs(ctx, at, "sendMessage", p, nil)
}

// Send delivers one message and reports whether Telegram accepted it.
func (b *Bot) Send(ctx context.Context, text string) error {
	if b == nil {
		return errOff
	}
	return b.send(ctx, text, "")
}

// Notify coalesces repeated warnings. Failed sends can be retried after a short cooldown.
func (b *Bot) Notify(ctx context.Context, key, text, id string) {
	if b == nil {
		return
	}
	if at := b.now(); at.token == "" || at.quiet && !slices.ContainsFunc(critical, func(prefix string) bool { return strings.HasPrefix(key, prefix) }) {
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
	at := b.now()
	m := u.Message
	var senderID int64
	if m != nil && m.From != nil {
		senderID = m.From.ID
	}
	if cb := u.Callback; cb != nil {
		if cb.Message == nil || cb.Message.Chat.ID != at.chat {
			return
		}
		if cb.From == nil || !at.senderAllowed(cb.From.ID) {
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
	if m == nil || m.Chat.ID != at.chat || !at.senderAllowed(senderID) || !strings.HasPrefix(m.Text, "/") {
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
	var last string
	for ctx.Err() == nil {
		wait, stop := context.WithCancel(ctx)
		b.mu.Lock()
		b.stop = stop
		b.mu.Unlock()
		at := b.now()
		if at.token != last { // numbers of messages belong to one bot
			offset, last = 0, at.token
		}
		if at.token == "" {
			pause(wait, 5*time.Second)
			stop()
			continue
		}
		var batch []update
		err := b.callAs(wait, at, "getUpdates", map[string]any{"offset": offset, "timeout": 25, "allowed_updates": []string{"message", "callback_query"}}, &batch)
		changed := wait.Err() != nil && ctx.Err() == nil
		stop()
		if changed {
			continue
		}
		b.mu.Lock()
		if err != nil {
			b.state = "помилка зв’язку"
		} else {
			b.state = "активний"
		}
		b.mu.Unlock()
		if err != nil {
			pause(ctx, 5*time.Second)
			continue
		}
		for _, u := range batch {
			if ctx.Err() != nil {
				return
			}
			if b.now().token != at.token {
				break // the message came to a bot that is no longer connected
			}
			if u.ID < offset {
				continue
			}
			b.handle(ctx, u, fn)
			offset = u.ID + 1
		}
	}
}

func pause(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
