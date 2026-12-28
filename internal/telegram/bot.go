// Package telegram provides a single-chat Telegram Bot API client.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

// critical alerts are delivered at once even in quiet mode: disk space, shadowban, studio/device
// ACTION_REQUIRED, QC failures, backup failures, API budget cap, prolonged collector outage, and missed digest.
var critical = []string{"disk", "shield:", "publisher:", "qc:", "device:", "backup", "budget", "collector", "digest"}

// groups are the rest of the alerts, which the owner may turn off. See config.TelegramEvents.
var groups = map[string][]string{
	"videos": {"video:"}, "posts": {"posted:"}, "failures": {"failed:", "generate:", "tts", "llm", "lang:"}, "autopilot": {"autopilot:", "auto:"},
}

type Bot struct {
	base  string // a server set by a test, "" to use the one from the settings
	http  *http.Client
	load  func() (config.Config, error) // nil for a bot with fixed credentials
	store *db.Store                     // keeps the number of the last message across restarts, may be nil

	mu      sync.Mutex
	at      access
	sent    map[string]time.Time
	pending map[string]action
	link    *link
	offset  map[string]int64
	reading FaultKind // how the last wait for messages ended
	sending FaultKind // how the last message ended
	polled  bool
	stop    context.CancelFunc // ends the current long poll, see Refresh
	clock   func() time.Time
}

// access is what a request needs. An empty token means the bot is off.
type access struct {
	token  string
	chat   int64
	api    string
	quiet  bool
	muted  []string
	people map[int64]Role
}

func newBot() *Bot {
	return &Bot{http: &http.Client{Timeout: 35 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		sent: map[string]time.Time{}, pending: map[string]action{}, offset: map[string]int64{}, clock: time.Now}
}

func New(token, chat string) *Bot {
	id, err := strconv.ParseInt(strings.TrimSpace(chat), 10, 64)
	if err != nil || id == 0 || strings.TrimSpace(token) == "" {
		return nil
	}
	b := newBot()
	b.at = access{token: token, chat: id, api: "https://api.telegram.org"}
	return b
}

// Live returns a bot that reads its settings before every request: connecting, replacing and disconnecting it in the
// window needs no restart. While it is not connected, it silently sends nothing.
func Live(load func() (config.Config, error)) *Bot {
	b := newBot()
	b.load = load
	return b
}

// Keep lets the bot remember the last message it has read, so a restart never carries out a command twice.
func (b *Bot) Keep(store *db.Store) *Bot { b.store = store; return b }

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
	if b.at.token != at.token || b.at.chat != at.chat {
		b.sending = ""
	}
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

// FromConfig applies quiet mode, the choice of events and the list of people. An invalid quiet setting keeps alerts on,
// an invalid list of people lets nobody in, an invalid address of the server turns the bot off.
func FromConfig(c config.Config) *Bot {
	b := New(c.TelegramBotToken, c.TelegramChatID)
	if b == nil {
		return nil
	}
	set, _ := c.Telegram()
	if set.API == "" {
		return nil
	}
	d, _ := c.Digest()
	b.at.api, b.at.quiet, b.at.muted, b.at.people = set.API, d.Quiet, set.Muted, roles(set.People)
	return b
}

// String prevents accidental disclosure when formatting the client in a log.
func (b *Bot) String() string { return "Telegram [redacted]" }

// Never expose transport errors, request URLs, API descriptions or response bodies.
func (b *Bot) call(ctx context.Context, method string, payload any, result any) error {
	return b.callAs(ctx, b.now(), method, payload, result)
}

func (b *Bot) callAs(ctx context.Context, at access, method string, payload any, result any) error {
	if at.token == "" {
		return &Fault{Kind: Off}
	}
	if method != "getUpdates" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return &Fault{Kind: Odd}
	}
	base := at.api
	if b.base != "" {
		base = b.base
	}
	var written atomic.Bool // the request left this computer: without an answer nobody knows whether the message has arrived
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { written.Store(true) }})
	req, err := http.NewRequestWithContext(ctx, "POST", base+"/bot"+at.token+"/"+method, bytes.NewReader(data))
	if err != nil {
		return &Fault{Kind: BadToken}
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.http.Do(req)
	if err != nil {
		if written.Load() {
			return &Fault{Kind: Unsure}
		}
		return &Fault{Kind: Offline}
	}
	defer res.Body.Close()
	var reply struct {
		OK          bool
		Result      json.RawMessage
		Description string
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		}
	}
	broken := json.NewDecoder(res.Body).Decode(&reply) != nil
	if res.StatusCode != 200 || !broken && !reply.OK {
		return fault(res.StatusCode, reply.Description, reply.Parameters.RetryAfter)
	}
	if broken || result != nil && json.Unmarshal(reply.Result, result) != nil {
		return &Fault{Kind: Unsure}
	}
	return nil
}

func (b *Bot) Check(ctx context.Context) error { return b.call(ctx, "getMe", map[string]string{}, nil) }

type button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

func (b *Bot) send(ctx context.Context, text string, buttons ...button) error {
	at := b.now()
	return b.sendTo(ctx, at, at.chat, text, buttons...)
}

func (b *Bot) sendTo(ctx context.Context, at access, chat int64, text string, buttons ...button) error {
	if at.token == "" {
		return &Fault{Kind: Off}
	}
	p := map[string]any{"chat_id": chat, "text": clean(text, at.token)}
	if len(buttons) > 0 {
		p["reply_markup"] = map[string]any{"inline_keyboard": [][]button{buttons}}
	}
	err := b.callAs(ctx, at, "sendMessage", p, nil)
	if chat == at.chat {
		b.mu.Lock()
		b.sending = KindOf(err)
		b.mu.Unlock()
	}
	return err
}

func clean(text, token string) string {
	if token != "" {
		text = strings.ReplaceAll(text, token, "[redacted]")
	}
	if r := []rune(text); len(r) > 3900 {
		text = string(r[:3899]) + "…"
	}
	return text
}

// Send delivers one message and reports whether Telegram accepted it.
func (b *Bot) Send(ctx context.Context, text string) error {
	if b == nil {
		return &Fault{Kind: Off}
	}
	return b.send(ctx, text)
}

func has(prefixes []string, key string) bool {
	return slices.ContainsFunc(prefixes, func(prefix string) bool { return strings.HasPrefix(key, prefix) })
}

// wants tells whether the owner asked for this message. What needs a person is never silenced.
func (a access) wants(key string) bool {
	if has(critical, key) {
		return true
	}
	return !a.quiet && !slices.ContainsFunc(a.muted, func(group string) bool { return has(groups[group], key) })
}

// Notify coalesces repeated warnings. Failed sends can be retried after a short cooldown. id is the video the message is
// about: people who may control the farm get buttons for it.
func (b *Bot) Notify(ctx context.Context, key, text, id string) {
	if b == nil {
		return
	}
	at := b.now()
	if at.token == "" || !at.wants(key) {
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
	var buttons []button
	if id != "" && len(id) <= 56 && at.controlled() {
		buttons = []button{{"Схвалити", "approve " + id}, {"Відхилити", "reject " + id}}
	}
	// A message without an answer may have arrived, so only a certain refusal is worth another try.
	if err := b.send(ctx, text, buttons...); err != nil && KindOf(err) != Unsure {
		b.mu.Lock()
		b.sent[key] = now.Add(time.Minute)
		b.mu.Unlock()
	}
}
