package telegram

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"strings"
	"time"

	"farms/internal/config"
)

// Role is what a person may ask of the farm. Nobody has one until the owner gives it on the computer: a new connection
// only brings messages.
type Role string

const (
	None    Role = ""
	View    Role = "view"
	Control Role = "control"
)

func roles(people []config.TelegramPerson) map[int64]Role {
	out := make(map[int64]Role, len(people))
	for _, p := range people {
		out[p.ID] = View
		if p.Control {
			out[p.ID] = Control
		}
	}
	return out
}

func (a access) controlled() bool {
	for _, role := range a.people {
		if role == Control {
			return true
		}
	}
	return false
}

// listens accepts the connected chat and the private chat of a person on the list. A message from any other chat does not
// exist for the farm, whoever wrote it.
func (a access) listens(chat, sender int64) bool {
	return chat == a.chat || chat == sender && a.people[sender] != None
}

// Desk carries out the commands. Views and Changes name them: whatever is in neither list is never carried out.
type Desk struct {
	Views   []string
	Changes []string
	Run     func(ctx context.Context, cmd string, args []string) string
	// Ask describes a change in words before it happens. A problem is shown instead when there is nothing to confirm.
	// What the confirmation carries out is bound by the question, so the tap applies to what was described.
	Ask func(ctx context.Context, cmd string, args []string) (question string, bound []string, problem string)
}

func (d Desk) help(role Role) string {
	text := "Команди перегляду\n" + strings.Join(d.Views, " ")
	if role == Control {
		text += "\n\nКоманди керування, кожна з підтвердженням\n" + strings.Join(d.Changes, " ")
	}
	return text
}

// action waits for the button of the person who asked for it. It lives in memory only: after a restart it is asked again.
type action struct {
	sender, chat int64
	token        string
	cmd          string
	args         []string
	question     string
	until        time.Time
}

const actionLife = 2 * time.Minute

func secret() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw) // never fails since Go 1.24
	return base64.RawURLEncoding.EncodeToString(raw)
}

// plan keeps the action and returns its code. The same request replaces its earlier copy, so a repeated command leaves one
// valid button.
func (b *Bot) plan(a action) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.clock()
	for code, old := range b.pending {
		if now.After(old.until) || old.sender == a.sender && old.chat == a.chat && old.cmd == a.cmd && slices.Equal(old.args, a.args) {
			delete(b.pending, code)
		}
	}
	a.until = now.Add(actionLife)
	code := secret()
	b.pending[code] = a
	return code
}

// take hands the action out once and only to the person who asked, in the same chat of the same bot.
func (b *Bot) take(code string, sender, chat int64, token string) (a action, found, own bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	a, found = b.pending[code]
	if !found || a.chat != chat || a.token != token {
		return action{}, false, false
	}
	if a.sender != sender {
		return action{}, true, false
	}
	delete(b.pending, code)
	return a, !b.clock().After(a.until), true
}

type person struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

func (p person) name() string {
	return strings.TrimSpace(p.FirstName + " " + p.LastName)
}

type message struct {
	ID   int64 `json:"message_id"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	From *person `json:"from"`
	Text string  `json:"text"`
}

type update struct {
	ID       int64    `json:"update_id"`
	Message  *message `json:"message"`
	Callback *struct {
		ID      string   `json:"id"`
		Data    string   `json:"data"`
		From    *person  `json:"from"`
		Message *message `json:"message"`
	} `json:"callback_query"`
}

func (b *Bot) handle(ctx context.Context, u update, desk Desk) {
	at := b.now()
	if at.token == "" {
		return
	}
	if u.Callback != nil {
		b.pressed(ctx, at, u, desk)
		return
	}
	m := u.Message
	if m == nil || m.From == nil || m.From.IsBot || !strings.HasPrefix(m.Text, "/") || !at.listens(m.Chat.ID, m.From.ID) {
		return
	}
	b.mu.Lock()
	if m.Chat.ID == at.chat {
		b.sending = "" // the person writes again, so the chat is open
	}
	b.mu.Unlock()
	role := at.people[m.From.ID]
	if role == None {
		if m.Chat.ID == m.From.ID { // the owner of the chat should know why nothing happens, a guest of a group should not
			_ = b.sendTo(ctx, at, m.Chat.ID, "Бот надсилає лише сповіщення. Дозволити команди можна на комп’ютері: «Налаштування → Підключення → Telegram».")
		}
		return
	}
	parts := strings.Fields(m.Text)
	cmd, _, _ := strings.Cut(parts[0], "@")
	b.ask(ctx, at, role, m.Chat.ID, m.From.ID, cmd, parts[1:], desk)
}

// ask carries out a look at once and puts a change into words first.
func (b *Bot) ask(ctx context.Context, at access, role Role, chat, sender int64, cmd string, args []string, desk Desk) {
	switch {
	case slices.Contains(desk.Views, cmd):
		if reply := desk.Run(ctx, cmd, args); reply != "" {
			_ = b.sendTo(ctx, at, chat, reply)
		}
	case !slices.Contains(desk.Changes, cmd):
		_ = b.sendTo(ctx, at, chat, desk.help(role))
	case role != Control:
		_ = b.sendTo(ctx, at, chat, "Ви можете лише переглядати. Дозвіл на керування дає власник ферми на комп’ютері.")
	default:
		question, bound, problem := desk.Ask(ctx, cmd, args)
		if question == "" {
			_ = b.sendTo(ctx, at, chat, problem)
			return
		}
		code := b.plan(action{sender: sender, chat: chat, token: at.token, cmd: cmd, args: bound, question: question})
		_ = b.sendTo(ctx, at, chat, question, button{"Підтвердити", "do " + code}, button{"Скасувати", "no " + code})
	}
}

func (b *Bot) pressed(ctx context.Context, at access, u update, desk Desk) {
	cb := u.Callback
	if cb.Message == nil || cb.From == nil || cb.From.IsBot || !at.listens(cb.Message.Chat.ID, cb.From.ID) {
		return
	}
	answer := func(text string) {
		_ = b.callAs(ctx, at, "answerCallbackQuery", map[string]string{"callback_query_id": cb.ID, "text": text}, nil)
	}
	chat, role := cb.Message.Chat.ID, at.people[cb.From.ID]
	if role != Control { // checked again here: the permission may have been taken away after the question
		answer("Ви не маєте дозволу на керування")
		return
	}
	kind, value, _ := strings.Cut(cb.Data, " ")
	switch kind {
	case "approve", "reject":
		answer("")
		b.ask(ctx, at, role, chat, cb.From.ID, "/"+kind, strings.Fields(value), desk)
	case "do", "no":
		a, found, own := b.take(value, cb.From.ID, chat, at.token)
		switch {
		case found && !own:
			answer("Підтвердити може лише той, хто надіслав команду")
		case !found:
			answer("Запит уже виконано або він застарів")
			if a.question != "" {
				b.close(ctx, at, chat, cb.Message.ID, a.question+"\n\nЧас вийшов, нічого не змінено. Надішліть команду ще раз.")
			}
		case kind == "no":
			answer("Скасовано")
			b.close(ctx, at, chat, cb.Message.ID, a.question+"\n\nСкасовано")
		default:
			answer("Виконую")
			b.close(ctx, at, chat, cb.Message.ID, a.question+"\n\n"+desk.Run(ctx, a.cmd, a.args))
		}
	default:
		answer("")
	}
}

// close writes the result over the question, which also takes its buttons away.
func (b *Bot) close(ctx context.Context, at access, chat, id int64, text string) {
	err := b.callAs(ctx, at, "editMessageText", map[string]any{"chat_id": chat, "message_id": id, "text": clean(text, at.token)}, nil)
	if err != nil && KindOf(err) != Unsure {
		_ = b.sendTo(ctx, at, chat, text)
	}
}
