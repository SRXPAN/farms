package telegram

import (
	"context"
	"crypto/subtle"
	"errors"
	"strings"
	"time"
)

// Identity is a bot as it introduces itself.
type Identity struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

// Account is the person who opened the link in Telegram.
type Account struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username,omitempty"`
}

// link waits for one person. Everything about it stays in memory: a restart or a refusal leaves the saved connection as it
// was, and the key of a new bot is written down only after the person on the computer has confirmed the account.
type link struct {
	id, code string
	token    string
	bot      Identity
	guest    bool // one more person for the connected bot
	until    time.Time
	found    *Account
	saving   bool
}

// LinkLife is the time to open the link, and once more the time to confirm the account.
const LinkLife = 10 * time.Minute

// LinkView is what the window shows. It never holds the key of the bot.
type LinkView struct {
	ID        string    `json:"id"`
	Stage     string    `json:"stage"` // open | found | expired
	Bot       Identity  `json:"bot"`
	Guest     bool      `json:"guest"`
	URL       string    `json:"url,omitempty"`
	Command   string    `json:"command,omitempty"`
	Found     *Account  `json:"found,omitempty"`
	ExpiresAt time.Time `json:"expires_at"`
	Trouble   string    `json:"trouble,omitempty"` // why the messages of this bot do not come
}

var ErrNoLink = errors.New("посилання вже використано або воно застаріло, створіть нове")

// StartLink makes a new one-time code and forgets the previous one.
func (b *Bot) StartLink(token string, bot Identity, guest bool) LinkView {
	b.relink(&link{id: secret(), code: secret(), token: token, bot: bot, guest: guest, until: b.clock().Add(LinkLife)})
	v, _ := b.Link()
	return v
}

// RenewLink makes a new code for the same bot: the last one has expired or a wrong person has opened it.
func (b *Bot) RenewLink(id string) error {
	b.mu.Lock()
	l := b.link
	b.mu.Unlock()
	if l == nil || l.id != id {
		return ErrNoLink
	}
	b.StartLink(l.token, l.bot, l.guest)
	return nil
}

// CancelLink forgets the code. The saved connection works on.
func (b *Bot) CancelLink() { b.relink(nil) }

// relink ends the present wait for messages only when another bot has to be read or the present one does not answer.
func (b *Bot) relink(l *link) {
	was := b.source().token
	b.mu.Lock()
	trouble := b.reading != ""
	b.link, b.reading = l, ""
	b.mu.Unlock()
	if trouble || b.source().token != was {
		b.Refresh()
	}
}

// Link shows the present link, if there is one.
func (b *Bot) Link() (LinkView, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	l := b.link
	if l == nil {
		return LinkView{}, false
	}
	v := LinkView{ID: l.id, Bot: l.bot, Guest: l.guest, ExpiresAt: l.until.UTC()}
	switch {
	case b.clock().After(l.until):
		v.Stage = "expired"
	case l.found != nil:
		found := *l.found
		v.Stage, v.Found = "found", &found
	default:
		v.Stage, v.Command = "open", "/start "+l.code
		v.URL = "https://t.me/" + l.bot.Username + "?start=" + l.code
		if b.reading != "" {
			v.Trouble = b.reading.Words()
		}
	}
	return v, true
}

// Confirm hands the found account and the key of its bot to save, once. Nothing the window sends chooses the recipient: it
// only names the link it has shown. When save fails, the person may confirm again.
func (b *Bot) Confirm(id string, save func(token string, bot Identity, who Account, guest bool) error) error {
	b.mu.Lock()
	l := b.link
	if l == nil || l.id != id || l.found == nil || l.saving || b.clock().After(l.until) {
		b.mu.Unlock()
		return ErrNoLink
	}
	l.saving = true
	token, bot, who, guest := l.token, l.bot, *l.found, l.guest
	b.mu.Unlock()
	err := save(token, bot, who, guest)
	b.mu.Lock()
	l.saving = false
	done := err == nil && b.link == l
	b.mu.Unlock()
	if done {
		b.relink(nil)
	}
	return err
}

// source is the bot whose messages are read now: the one being linked, otherwise the connected one.
func (b *Bot) source() access {
	at := b.now()
	b.mu.Lock()
	l := b.link
	active := l != nil && l.token != at.token && !b.clock().After(l.until)
	b.mu.Unlock()
	if !active {
		return at
	}
	from := access{token: l.token, api: at.api}
	if from.api == "" && b.load != nil {
		if c, err := b.load(); err == nil {
			set, _ := c.Telegram()
			from.api = set.API
		}
	}
	if from.api == "" && b.base == "" {
		return access{}
	}
	return from
}

// arrived looks for the code of the link and reports whether the message was about it.
func (b *Bot) arrived(ctx context.Context, at access, u update) bool {
	m := u.Message
	if m == nil || m.From == nil {
		return false
	}
	parts := strings.Fields(m.Text)
	if len(parts) != 2 || parts[0] != "/start" {
		return false
	}
	// A code shown in a group or carried over by another bot proves nothing about a person.
	if m.Chat.Type != "private" || m.Chat.ID != m.From.ID || m.From.ID <= 0 || m.From.IsBot {
		return true
	}
	b.mu.Lock()
	l := b.link
	if l == nil || l.token != at.token || subtle.ConstantTimeCompare([]byte(l.code), []byte(parts[1])) != 1 {
		b.mu.Unlock()
		return true // a stranger learns nothing about the farm
	}
	text := "Цей код уже використано або він застарів. Створіть нове посилання на комп’ютері."
	if now := b.clock(); l.found == nil && !now.After(l.until) {
		l.found = &Account{ID: m.From.ID, Name: m.From.name(), Username: m.From.Username}
		l.until = now.Add(LinkLife)
		text = "Акаунт знайдено. Поверніться до комп’ютера й підтвердьте його."
	}
	b.mu.Unlock()
	_ = b.sendTo(ctx, at, m.Chat.ID, text)
	return true
}
