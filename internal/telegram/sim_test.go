package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
)

// sim is a Bot API server on this computer. It keeps a queue for every bot and writes down what it was asked.
type sim struct {
	*httptest.Server
	t       *testing.T
	mu      sync.Mutex
	queue   map[string][]update
	calls   []call
	readers map[string]int // waits for messages open right now
	most    int
	refuse  func(token, method string) (status int, text string) // 0 lets the request through, -1 drops the answer
}

type call struct {
	token, method string
	chat          int64
	text          string
	buttons       []button
}

func newSim(t *testing.T) *sim {
	t.Helper()
	s := &sim{t: t, queue: map[string][]update{}, readers: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *sim) serve(w http.ResponseWriter, r *http.Request) {
	token, method, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	var p struct {
		Chat   int64  `json:"chat_id"`
		Offset int64  `json:"offset"`
		Text   string `json:"text"`
		Markup struct {
			Rows [][]button `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	_ = json.NewDecoder(r.Body).Decode(&p)
	c := call{token: token, method: method, chat: p.Chat, text: p.Text}
	if len(p.Markup.Rows) > 0 {
		c.buttons = p.Markup.Rows[0]
	}
	s.mu.Lock()
	refuse := s.refuse
	if method != "getUpdates" {
		s.calls = append(s.calls, c)
	}
	s.mu.Unlock()
	if refuse != nil {
		if status, text := refuse(token, method); status > 0 {
			w.WriteHeader(status)
			fmt.Fprintf(w, `{"ok":false,"error_code":%d,"description":%q}`, status, text)
			return
		} else if status < 0 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
	}
	if method != "getUpdates" {
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1}}`)
		return
	}
	s.mu.Lock()
	s.readers[token]++
	s.most = max(s.most, s.readers[token])
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.readers[token]--; s.mu.Unlock() }()
	for until := time.Now().Add(150 * time.Millisecond); time.Now().Before(until) && r.Context().Err() == nil; time.Sleep(5 * time.Millisecond) {
		s.mu.Lock()
		s.queue[token] = slices.DeleteFunc(s.queue[token], func(u update) bool { return u.ID < p.Offset })
		raw, _ := json.Marshal(s.queue[token])
		empty := len(s.queue[token]) == 0
		s.mu.Unlock()
		if !empty {
			fmt.Fprintf(w, `{"ok":true,"result":%s}`, raw)
			return
		}
	}
	fmt.Fprint(w, `{"ok":true,"result":[]}`)
}

func (s *sim) add(token string, u ...update) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queue[token] = append(s.queue[token], u...)
}

func (s *sim) take() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

// expect waits for n requests: a message is marked as read before it is answered.
func (s *sim) expect(n int) []call {
	s.t.Helper()
	until(s.t, "відповідь бота", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.calls) >= n })
	return s.take()
}

func (s *sim) set(refuse func(token, method string) (int, string)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = refuse
}

func said(id, chat, from int64, text string) update {
	m := &message{ID: id, From: &person{ID: from, FirstName: "Оля"}, Text: text}
	m.Chat.ID, m.Chat.Type = chat, "private"
	if chat < 0 {
		m.Chat.Type = "supergroup"
	}
	return update{ID: id, Message: m}
}

func press(id, chat, from int64, data string) update {
	var u update
	raw := fmt.Sprintf(`{"update_id":%d,"callback_query":{"id":"cb%d","from":{"id":%d},"data":%q,"message":{"message_id":%d,"chat":{"id":%d}}}}`, id, id, from, data, id, chat)
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		panic(err)
	}
	return u
}

// desk counts what was really carried out.
type journal struct {
	mu  sync.Mutex
	ran []string
}

func (j *journal) desk() Desk {
	return Desk{Views: []string{"/status"}, Changes: []string{"/approve", "/reject", "/cleanup"},
		Run: func(_ context.Context, cmd string, args []string) string {
			j.mu.Lock()
			defer j.mu.Unlock()
			j.ran = append(j.ran, strings.Join(append([]string{cmd}, args...), " "))
			return "готово"
		},
		Ask: func(_ context.Context, cmd string, args []string) (string, []string, string) {
			if cmd == "/approve" && len(args) != 1 {
				return "", nil, "/approve <номер>"
			}
			return "Виконати " + strings.Join(append([]string{cmd}, args...), " ") + "?", args, ""
		}}
}

func (j *journal) take() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := j.ran
	j.ran = nil
	return out
}

func settings(token, chat string, extra ...string) config.Config {
	c := config.Config{TelegramBotToken: token, TelegramChatID: chat, Extras: map[string]string{}}
	for i := 0; i < len(extra); i += 2 {
		c.Extras[extra[i]] = extra[i+1]
	}
	return c
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("не дочекались: " + what)
}
