package telegram

import (
	"errors"
	"strings"
	"time"
)

// FaultKind tells the reasons of a failure apart. The owner does something different about each of them.
type FaultKind string

const (
	Off      FaultKind = "off"      // not connected
	BadToken FaultKind = "bad_key"  // the key was revoked or mistyped
	Blocked  FaultKind = "blocked"  // the person stopped the bot or removed it from the group
	NoChat   FaultKind = "no_chat"  // the bot does not know this chat
	Conflict FaultKind = "conflict" // another program reads the messages of this bot
	Webhook  FaultKind = "webhook"  // the messages of this bot go to a server
	Limit    FaultKind = "limit"    // too many messages
	Offline  FaultKind = "network"  // the request did not reach Telegram
	Unsure   FaultKind = "unsure"   // the request left, the answer did not come: the message may have been delivered
	Odd      FaultKind = "odd"
)

var words = map[FaultKind]string{
	Off:      "Telegram не підключено",
	BadToken: "Telegram не приймає ключ бота. Замініть ключ у «Налаштування → Підключення»",
	Blocked:  "Бота заблоковано або вилучено з чату. Відкрийте бота в Telegram і натисніть «Запустити»",
	NoChat:   "Бот не бачить вашого чату. Відкрийте бота в Telegram і натисніть «Запустити» або прив’яжіть акаунт ще раз",
	Conflict: "Повідомлення цього бота вже читає інша програма. Закрийте її або створіть для ферми окремого бота",
	Webhook:  "Бот під’єднаний до іншого сервісу, тому команди не надходять. Від’єднайте його там або створіть для ферми окремого бота",
	Limit:    "Telegram просить зачекати: забагато повідомлень поспіль",
	Offline:  "Telegram не відповідає. Перевірте інтернет",
	Unsure:   "Telegram не підтвердив отримання. Повідомлення могло прийти, перевірте чат перед повтором",
	Odd:      "Telegram відповів незвично. Спробуйте пізніше",
}

// Words explains the reason to the owner.
func (k FaultKind) Words() string { return words[k] }

// Fault is the only error of this package that crosses its border. It carries neither the address nor the answer.
type Fault struct {
	Kind FaultKind
	Wait time.Duration // how long Telegram asked to wait
}

func (f *Fault) Error() string { return f.Kind.Words() }

// KindOf returns "" for a success.
func KindOf(err error) FaultKind {
	if err == nil {
		return ""
	}
	var f *Fault
	if errors.As(err, &f) {
		return f.Kind
	}
	return Odd
}

// The text of a refusal is only compared, never shown: codes alone do not tell a webhook from a second reader.
func fault(status int, text string, retry int) *Fault {
	text = strings.ToLower(text)
	f := &Fault{Kind: Odd, Wait: time.Duration(max(retry, 0)) * time.Second}
	switch {
	case status == 401 || status == 404:
		f.Kind = BadToken
	case status == 403:
		f.Kind = Blocked
	case status == 400 && strings.Contains(text, "chat"):
		f.Kind = NoChat
	case status == 409 && strings.Contains(text, "webhook"):
		f.Kind = Webhook
	case status == 409:
		f.Kind = Conflict
	case status == 429:
		f.Kind = Limit
	case status >= 500:
		f.Kind = Unsure
	}
	return f
}

// State is how the connection works right now.
type State struct {
	Kind FaultKind `json:"kind"` // "" works, "off" is not connected, "waiting" has not asked yet
	Text string    `json:"text"`
}

const waiting FaultKind = "waiting"

func (b *Bot) State() State {
	if !b.Ready() {
		return State{Off, Off.Words()}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// A refused key or chat matters more than the wait for commands.
	for _, kind := range []FaultKind{b.sending, b.reading} {
		if kind != "" && kind != Unsure {
			return State{kind, kind.Words()}
		}
	}
	if !b.polled {
		return State{waiting, "Бот починає роботу"}
	}
	return State{"", "Бот на зв’язку"}
}

func (b *Bot) Status() string {
	switch s := b.State(); s.Kind {
	case Off:
		return "вимкнено"
	case waiting:
		return "налаштовано"
	case "":
		return "активний"
	default:
		return "помилка: " + s.Text
	}
}
