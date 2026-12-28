package config

import (
	"errors"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// TelegramEvents are the groups of messages an owner may turn off. Messages that need a person are in none of them.
var TelegramEvents = []string{"videos", "posts", "failures", "autopilot"}

// TelegramPerson may send commands to the bot. Control adds the commands that change something.
type TelegramPerson struct {
	ID      int64
	Control bool
}

// Telegram holds what the bot may do and for whom. The key and the chat stay in Config.
type Telegram struct {
	API    string // the address of the Bot API. A wrong address leaves it empty, and that turns the bot off
	People []TelegramPerson
	Muted  []string
}

// Telegram returns the settings of the bot. One wrong item of a list empties the whole list: a slip of the pen must never
// let anybody in. A person without a role only looks.
func (c Config) Telegram() (Telegram, error) {
	var t Telegram
	var errs []error
	if raw := c.Value("TELEGRAM_ALLOWED_USER_IDS"); raw != "" {
		people, err := telegramPeople(raw)
		errs = append(errs, err)
		t.People = people
	}
	if raw := c.Value("TELEGRAM_MUTED_EVENTS"); raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			if part = strings.TrimSpace(part); !slices.Contains(TelegramEvents, part) {
				errs = append(errs, errors.New("TELEGRAM_MUTED_EVENTS може містити лише "+strings.Join(TelegramEvents, ", ")))
				t.Muted = nil
				break
			}
			t.Muted = append(t.Muted, part)
		}
	}
	t.API = "https://api.telegram.org"
	if raw := strings.TrimRight(c.Value("TELEGRAM_API_URL"), "/"); raw != "" {
		if t.API = raw; !localServer(raw) {
			t.API = ""
			errs = append(errs, errors.New("TELEGRAM_API_URL має бути адресою на цьому комп’ютері, наприклад http://127.0.0.1:8081"))
		}
	}
	return t, errors.Join(errs...)
}

// The key of the bot is a part of every address, so another computer never becomes its server.
func localServer(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

func telegramPeople(raw string) ([]TelegramPerson, error) {
	var out []TelegramPerson
	for part := range strings.SplitSeq(raw, ",") {
		number, role, named := strings.Cut(strings.TrimSpace(part), ":")
		id, err := strconv.ParseInt(number, 10, 64)
		if err != nil || id <= 0 || named && role != "view" && role != "control" {
			return nil, errors.New("TELEGRAM_ALLOWED_USER_IDS містить помилку, тому команди вимкнено для всіх. Приклад: 123456789:view, 987654321:control")
		}
		if slices.ContainsFunc(out, func(p TelegramPerson) bool { return p.ID == id }) {
			return nil, errors.New("TELEGRAM_ALLOWED_USER_IDS містить одну людину двічі, тому команди вимкнено для всіх")
		}
		out = append(out, TelegramPerson{ID: id, Control: role == "control"})
	}
	return out, nil
}

// FormatTelegramPeople writes the list the way Telegram reads it.
func FormatTelegramPeople(people []TelegramPerson) string {
	parts := make([]string, 0, len(people))
	for _, p := range people {
		role := ":view"
		if p.Control {
			role = ":control"
		}
		parts = append(parts, strconv.FormatInt(p.ID, 10)+role)
	}
	return strings.Join(parts, ",")
}
