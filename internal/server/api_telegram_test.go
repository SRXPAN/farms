package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/telegram"
)

// botAPI is a Telegram server on this computer with bots, their queues and their faults.
type botAPI struct {
	*httptest.Server
	mu      sync.Mutex
	names   map[string]string // key -> username, a missing key is unknown to Telegram
	hooks   map[string]string
	queue   map[string][]string
	sent    []string // "<bot> <chat> <text>"
	methods []string
	status  int // the answer to a new message, 0 is fine
	last    int64
}

func newBotAPI(t *testing.T, s *Server) *botAPI {
	t.Helper()
	b := &botAPI{names: map[string]string{}, hooks: map[string]string{}, queue: map[string][]string{}, last: 100}
	b.Server = httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(b.Close)
	s.bot.At(b.URL)
	s.prober.Address = func(real string) string { return strings.Replace(real, "https://api.telegram.org", b.URL, 1) }
	return b
}

func (b *botAPI) serve(w http.ResponseWriter, r *http.Request) {
	token, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	var p struct {
		Chat   json.Number `json:"chat_id"`
		Text   string
		Offset int64
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.methods = append(b.methods, method)
	name, known := b.names[token]
	id, _, _ := strings.Cut(token, ":")
	switch {
	case !known:
		w.WriteHeader(401)
		fmt.Fprint(w, `{"ok":false}`)
	case method == "getMe":
		fmt.Fprintf(w, `{"ok":true,"result":{"id":%s,"username":%q,"first_name":"Ферма"}}`, id, name)
	case method == "getWebhookInfo":
		fmt.Fprintf(w, `{"ok":true,"result":{"url":%q}}`, b.hooks[token])
	case method == "getUpdates":
		b.queue[token] = slices.DeleteFunc(b.queue[token], func(u string) bool {
			n, _ := strconv.ParseInt(strings.TrimPrefix(strings.SplitN(u, ",", 2)[0], `{"update_id":`), 10, 64)
			return n < p.Offset
		})
		if len(b.queue[token]) == 0 {
			b.mu.Unlock()
			time.Sleep(10 * time.Millisecond)
			b.mu.Lock()
		}
		fmt.Fprintf(w, `{"ok":true,"result":[%s]}`, strings.Join(b.queue[token], ","))
	case method == "sendMessage" && b.status != 0:
		w.WriteHeader(b.status)
		fmt.Fprint(w, `{"ok":false,"description":"Forbidden: bot was blocked by the user"}`)
	default:
		if method == "sendMessage" {
			b.sent = append(b.sent, token+" "+p.Chat.String()+" "+p.Text)
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":5}}`)
	}
}

func (b *botAPI) writes(token string, from int64, name, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.last++
	b.queue[token] = append(b.queue[token], fmt.Sprintf(`{"update_id":%d,"message":{"message_id":1,"chat":{"id":%d,"type":"private"},"from":{"id":%d,"first_name":%q,"username":"user%d"},"text":%q}}`, b.last, from, from, name, from, text))
}

func (b *botAPI) take() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := b.sent
	b.sent = nil
	return out
}

func (b *botAPI) with(change func()) { b.mu.Lock(); defer b.mu.Unlock(); change() }

func viewOf(t *testing.T, s *Server) telegramView {
	t.Helper()
	var v telegramView
	if err := json.Unmarshal(do(t, s.Handler(), "GET", "/api/telegram", nil, nil).Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func reach(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("не дочекались:", what)
}

type fields = map[string]any

// The whole way of a buyer: a new bot, a link instead of a number, a confirmation on the computer, a test, a second
// person, a permission and its removal, a new key, another owner and the end of the connection.
func TestTelegramFromBotToMessage(t *testing.T) {
	const one, renewed, two = "111:key-one", "111:key-new", "222:key-two"
	s := connectFarm(t, "")
	api := newBotAPI(t, s)
	api.names = map[string]string{one: "farm_bot", two: "second_bot"}
	ctx, cancel := context.WithCancel(context.Background())
	stop := s.startMaintenance(ctx)
	defer func() { cancel(); stop() }()

	post(t, s, "/api/telegram/link", fields{}, 400)
	post(t, s, "/api/telegram/link", fields{"guest": true}, 400)
	for _, bad := range []string{"farm_bot", "111:key/one", "https://t.me/farm_bot"} {
		post(t, s, "/api/telegram/link", fields{"token": bad}, 400)
	}
	if body := post(t, s, "/api/telegram/link", fields{"token": "999:unknown"}, 422); !strings.Contains(body, "bad_key") {
		t.Fatal(body)
	}
	api.with(func() { api.hooks[one] = "https://other.example.com/hook" })
	if body := post(t, s, "/api/telegram/link", fields{"token": one}, 422); !strings.Contains(body, "webhook") || strings.Contains(body, "other.example.com") {
		t.Fatal(body)
	}
	api.with(func() { delete(api.hooks, one) })
	if viewOf(t, s).Link != nil || value(t, s, "TELEGRAM_BOT_TOKEN") != "" {
		t.Fatal("після відмови щось лишилося")
	}

	body := post(t, s, "/api/telegram/link", fields{"token": " " + one + " "}, 200)
	v := viewOf(t, s)
	if v.Link == nil || v.Link.Stage != "open" || len(v.Link.QR) < 21 || strings.Contains(body, "key-one") || value(t, s, "TELEGRAM_BOT_TOKEN") != "" {
		t.Fatal(body)
	}
	id, command := v.Link.ID, v.Link.Command
	post(t, s, "/api/telegram/link/confirm", fields{"id": id}, 409) // nobody has opened it yet
	api.writes(one, 55, "Оля", command)
	reach(t, "акаунт", func() bool { v = viewOf(t, s); return v.Link != nil && v.Link.Stage == "found" })
	if v.Link.Found.ID != 55 || v.Link.Found.Name != "Оля" || value(t, s, "TELEGRAM_CHAT_ID") != "" || v.Link.Bot.Username != "farm_bot" {
		t.Fatalf("%+v", v.Link)
	}
	post(t, s, "/api/telegram/link/confirm", fields{"id": "other"}, 409)
	// "This is not me": the found account is forgotten together with its code, the key of the bot is not asked for again.
	post(t, s, "/api/telegram/link/renew", fields{"id": "other"}, 409)
	post(t, s, "/api/telegram/link/renew", fields{"id": id}, 200)
	post(t, s, "/api/telegram/link/confirm", fields{"id": id}, 409)
	api.writes(one, 55, "Оля", command)
	v = viewOf(t, s)
	id = v.Link.ID
	if v.Link.Stage != "open" || v.Link.Command == command {
		t.Fatalf("%+v", v.Link)
	}
	api.writes(one, 55, "Оля", v.Link.Command)
	reach(t, "акаунт за новим кодом", func() bool { return viewOf(t, s).Link.Stage == "found" })
	post(t, s, "/api/telegram/link/confirm", fields{"id": id, "chat_id": "66"}, 400) // the recipient cannot be sent in
	post(t, s, "/api/telegram/link/confirm", fields{"id": id}, 200)
	post(t, s, "/api/telegram/link/confirm", fields{"id": id}, 409)
	v = viewOf(t, s)
	if v.Link != nil || v.Chat != "private" || len(v.People) != 1 || v.People[0].Role != telegram.None || v.People[0].Name != "Оля @user55" || v.Connection.Account != "@farm_bot" {
		t.Fatalf("%+v", v)
	}

	// Only messages: the owner cannot run anything until the permission is given here.
	api.take()
	api.writes(one, 55, "Оля", "/status")
	reach(t, "пояснення", func() bool { return strings.Contains(strings.Join(api.take(), ""), "лише сповіщення") })
	post(t, s, "/api/telegram/people", fields{"id": 777, "role": "control"}, 400)
	post(t, s, "/api/telegram/people", fields{"id": 55, "role": "owner"}, 400)
	post(t, s, "/api/telegram/people", fields{"id": 55, "role": "view"}, 200)
	api.writes(one, 55, "Оля", "/topics")
	reach(t, "перегляд", func() bool { return strings.Contains(strings.Join(api.take(), ""), "Тем немає") })

	// The test: the answer of Telegram and the word of the person are two different facts.
	post(t, s, "/api/telegram/received", fields{"received": true}, 409)
	if body = post(t, s, "/api/maintenance/telegram/test", fields{}, 200); !strings.Contains(body, "Telegram прийняв") {
		t.Fatal(body)
	}
	if v = viewOf(t, s); v.Test == nil || v.Test.Received != nil {
		t.Fatalf("%+v", v.Test)
	}
	post(t, s, "/api/telegram/received", fields{}, 400)
	post(t, s, "/api/telegram/received", fields{"received": true}, 200)
	if v = viewOf(t, s); v.Test.Received == nil || !*v.Test.Received || len(api.take()) != 1 {
		t.Fatal("підтвердження або зайве повідомлення")
	}
	post(t, s, "/api/telegram/digest", fields{}, 200)
	if got := api.take(); len(got) != 1 || !strings.Contains(got[0], "Звіт за добу") {
		t.Fatal(got)
	}

	// One more person gets only what the owner chooses and loses it at once.
	post(t, s, "/api/telegram/link", fields{"guest": true}, 200)
	v = viewOf(t, s)
	api.writes(one, 66, "Ігор", v.Link.Command)
	reach(t, "друга людина", func() bool { return viewOf(t, s).Link.Stage == "found" })
	post(t, s, "/api/telegram/link/confirm", fields{"id": v.Link.ID, "role": "control"}, 200)
	if got := value(t, s, "TELEGRAM_ALLOWED_USER_IDS"); got != "55:view,66:control" || value(t, s, "TELEGRAM_CHAT_ID") != "55" {
		t.Fatal(got)
	}
	api.take()
	api.writes(one, 66, "Ігор", "/backup")
	reach(t, "запитання перед дією", func() bool {
		return strings.Contains(strings.Join(api.take(), ""), "Створити резервну копію бази?")
	})
	post(t, s, "/api/telegram/people", fields{"id": 66, "role": ""}, 200)
	api.writes(one, 66, "Ігор", "/backup")
	api.writes(one, 55, "Оля", "/topics")
	reach(t, "після відкликання", func() bool {
		all := strings.Join(api.take(), "\n")
		if strings.Contains(all, " 66 ") {
			t.Fatal("відповідь людині без дозволу")
		}
		return strings.Contains(all, "Тем немає")
	})

	// A new key of the same bot needs no link, a refused one leaves the old at work.
	post(t, s, "/api/telegram/link", fields{"token": renewed}, 422)
	api.with(func() { api.names[renewed] = "farm_bot" })
	post(t, s, "/api/telegram/link", fields{"token": renewed}, 200)
	if v = viewOf(t, s); v.Link != nil || value(t, s, "TELEGRAM_BOT_TOKEN") != renewed || value(t, s, "TELEGRAM_CHAT_ID") != "55" || len(v.People) != 1 {
		t.Fatalf("%+v", v)
	}

	// Another bot for another owner: the old one works until the confirmation, and its people do not come along.
	post(t, s, "/api/telegram/link", fields{"token": two}, 200)
	v = viewOf(t, s)
	if value(t, s, "TELEGRAM_BOT_TOKEN") != renewed || post(t, s, "/api/maintenance/telegram/test", fields{}, 200) == "" {
		t.Fatal("заміна зачепила робочого бота")
	}
	if got := api.take(); len(got) != 1 || !strings.HasPrefix(got[0], renewed+" 55 ") {
		t.Fatal(got)
	}
	api.writes(two, 88, "Марко", v.Link.Command)
	reach(t, "інший власник", func() bool { return viewOf(t, s).Link.Stage == "found" })
	post(t, s, "/api/telegram/link/confirm", fields{"id": v.Link.ID}, 200)
	if v = viewOf(t, s); v.People[0].ID != 88 || len(v.People) != 1 || value(t, s, "TELEGRAM_ALLOWED_USER_IDS") != "" || v.Test != nil {
		t.Fatalf("%+v", v)
	}

	api.with(func() { api.status = 403 })
	if body = post(t, s, "/api/maintenance/telegram/test", fields{}, 502); !strings.Contains(body, `"kind":"blocked"`) {
		t.Fatal(body)
	}
	if v = viewOf(t, s); v.State.Kind != telegram.Blocked || v.Connection.Kind != "setting" {
		t.Fatalf("%+v", v)
	}
	api.with(func() { api.status = 0 })

	post(t, s, "/api/integrations/disconnect", fields{"check": "telegram"}, 200)
	if v = viewOf(t, s); v.State.Kind != telegram.Off || v.Chat != "" || len(v.People) != 0 || v.Test != nil || value(t, s, "TELEGRAM_BOT_TOKEN") != "" {
		t.Fatalf("%+v", v)
	}
	post(t, s, "/api/maintenance/telegram/test", fields{}, 400)
	api.with(func() {
		if slices.Contains(api.methods, "deleteWebhook") || slices.Contains(api.methods, "setWebhook") || slices.Contains(api.methods, "logOut") {
			t.Error("програма змінила чужі налаштування бота")
		}
	})
}

// A restart and a cancelled link leave the saved connection as it was.
func TestUnfinishedLinkChangesNothing(t *testing.T) {
	s := connectFarm(t, "TELEGRAM_BOT_TOKEN=111:key-one\nTELEGRAM_CHAT_ID=55\n")
	api := newBotAPI(t, s)
	api.names = map[string]string{"111:key-one": "farm_bot", "222:key-two": "second_bot"}
	post(t, s, "/api/telegram/link", fields{"token": "222:key-two"}, 200)
	post(t, s, "/api/telegram/link/cancel", fields{}, 200)
	if viewOf(t, s).Link != nil || value(t, s, "TELEGRAM_BOT_TOKEN") != "111:key-one" {
		t.Fatal("скасування щось змінило")
	}
	post(t, s, "/api/telegram/link", fields{"token": "222:key-two"}, 200)
	again, err := New(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	if v := viewOf(t, again); v.Link != nil || v.Chat != "private" || v.People[0].Role != telegram.None {
		t.Fatalf("%+v", v)
	}
	t.Setenv("TELEGRAM_BOT_TOKEN", "111:key-one")
	post(t, s, "/api/telegram/link", fields{"token": "222:key-two"}, 409)
	if !viewOf(t, s).Fixed {
		t.Fatal("вікно не знає, що ключ задає Windows")
	}
}

func TestDamagedListLocksEverybodyOut(t *testing.T) {
	s := connectFarm(t, "TELEGRAM_BOT_TOKEN=111:key-one\nTELEGRAM_CHAT_ID=-100\nTELEGRAM_ALLOWED_USER_IDS=101:control;202\n")
	newBotAPI(t, s)
	if v := viewOf(t, s); v.PeopleError == "" || strings.Contains(v.PeopleError, "TELEGRAM_") || len(v.People) != 0 || v.Chat != "group" {
		t.Fatalf("%+v", v)
	}
	post(t, s, "/api/telegram/people", fields{"id": 101, "role": "control"}, 400)
	post(t, s, "/api/telegram/people", fields{"reset": true}, 200)
	if v := viewOf(t, s); v.PeopleError != "" || value(t, s, "TELEGRAM_ALLOWED_USER_IDS") != "" {
		t.Fatalf("%+v", v)
	}
	save(t, s, "telegram", map[string]string{"TELEGRAM_DIGEST_TZ": "Mars/Base"}, 400)
	save(t, s, "telegram", map[string]string{"TELEGRAM_DIGEST_ENABLED": "true", "TELEGRAM_DIGEST_TZ": "Europe/Kyiv", "TELEGRAM_DIGEST_HOUR": "8", "TELEGRAM_MUTED_EVENTS": "videos,posts"}, 200)
	if v := viewOf(t, s); !v.Digest.Enabled || v.Digest.Zone != "Europe/Kyiv" || v.Digest.Next == "" || len(v.Muted) != 2 {
		t.Fatalf("%+v", v)
	}
}

// Every change has words of its own, and what cannot be done gets no button.
func TestEveryChangeIsPutIntoWords(t *testing.T) {
	s, _, _ := newTestServer(t)
	ctx := context.Background()
	for _, cmd := range telegramChanges {
		if question, problem := s.telegramAsk(ctx, cmd, []string{"a", "b", "c"}); question != "" && cmd != "/backup" && cmd != "/cleanup" || question+problem == "" {
			t.Errorf("%s: %q %q", cmd, question, problem)
		}
		if slices.Contains(telegramViews, cmd) {
			t.Error(cmd, "є в обох списках")
		}
	}
	for cmd, args := range map[string][]string{"/approve": {"var_none"}, "/generate": {"none"}, "/autopilot": {"maybe"}, "/format": nil} {
		if question, problem := s.telegramAsk(ctx, cmd, args); question != "" || problem == "" {
			t.Errorf("%s: %q", cmd, question)
		}
	}
	for cmd, args := range map[string][]string{"/autopilot": {"on"}, "/publish": nil, "/reset": {"acc_1"}, "/backup": nil, "/cleanup": nil} {
		if question, _ := s.telegramAsk(ctx, cmd, args); !strings.HasSuffix(strings.TrimSpace(question), "?") && !strings.Contains(question, "? ") {
			t.Errorf("%s: %q", cmd, question)
		}
	}
}
