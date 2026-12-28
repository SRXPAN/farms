package telegram

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
)

func TestLinkingAnAccount(t *testing.T) {
	s, j := newSim(t), &journal{}
	var mu sync.Mutex
	cfg := settings("1:old", "77", people, "77:control")
	b := Live(func() (config.Config, error) { mu.Lock(); defer mu.Unlock(); return cfg, nil }).Keep(store(t))
	b.At(s.URL)
	now := time.Now()
	b.clock = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Poll(ctx, j.desk()); close(done) }()
	defer func() { cancel(); <-done }()

	v := b.StartLink("2:new", Identity{ID: 2, Username: "new_farm_bot"}, false)
	if v.Stage != "open" || !regexp.MustCompile(`^https://t\.me/new_farm_bot\?start=[A-Za-z0-9_-]{22}$`).MatchString(v.URL) || strings.Contains(v.URL, "2:new") {
		t.Fatalf("%+v", v)
	}
	code := strings.TrimPrefix(v.Command, "/start ")
	stage := func() string { v, _ := b.Link(); return v.Stage }

	// Neither a wrong code, a group, another bot nor somebody writing in a foreign chat is a found account.
	group := said(23, -100, 55, "/start "+code)
	robot := said(24, 56, 56, "/start "+code)
	robot.Message.From.IsBot = true
	s.add("2:new", said(20, 55, 55, "/start wrong"), said(21, 55, 55, "/start"), said(22, 55, 58, "/start "+code), group, robot, said(25, 55, 55, "/status"))
	s.add("1:old", said(9, 77, 77, "/start "+code))
	until(t, "черга нового бота", func() bool { return b.next(ctx, "2:new") == 26 })
	if stage() != "open" || len(s.take()) != 0 || len(j.take()) != 0 {
		t.Fatal("чуже повідомлення щось змінило")
	}
	if err := b.Confirm(v.ID, func(string, Identity, Account, bool) error {
		t.Error("збережено без акаунта")
		return nil
	}); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
	// The connected bot keeps bringing alerts while the new one is being linked.
	b.Notify(ctx, "disk", "мало місця", "")
	if c := s.take(); len(c) != 1 || c[0].token != "1:old" {
		t.Fatalf("%+v", c)
	}

	s.add("2:new", said(30, 55, 55, "/start "+code), said(31, 66, 66, "/start "+code))
	until(t, "знайдений акаунт", func() bool { return b.next(ctx, "2:new") == 32 })
	got, _ := b.Link()
	if got.Stage != "found" || got.Found.ID != 55 || got.Found.Name != "Оля" || got.URL != "" {
		t.Fatalf("%+v", got)
	}
	told := s.expect(2)
	if len(told) != 2 || told[0].chat != 55 || !strings.Contains(told[0].text, "знайдено") || told[1].chat != 66 || !strings.Contains(told[1].text, "уже використано") {
		t.Fatalf("%+v", told)
	}
	if err := b.Confirm("other", nil); !errors.Is(err, ErrNoLink) {
		t.Fatal(err)
	}
	if err := b.Confirm(v.ID, func(string, Identity, Account, bool) error { return errors.New("диск") }); err == nil || stage() != "found" {
		t.Fatal("збій запису мав лишити посилання")
	}
	if err := b.Confirm(v.ID, func(token string, bot Identity, who Account, guest bool) error {
		if token != "2:new" || who.ID != 55 || guest {
			t.Error(bot, who)
		}
		if err := b.Confirm(v.ID, nil); !errors.Is(err, ErrNoLink) {
			t.Error("два підтвердження водночас")
		}
		mu.Lock()
		cfg = settings(token, "55")
		mu.Unlock()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := b.Confirm(v.ID, nil); !errors.Is(err, ErrNoLink) {
		t.Fatal("посилання спрацювало двічі")
	}
	s.add("2:new", said(40, 55, 55, "/status"), said(41, 66, 66, "/status"))
	until(t, "відповідь власнику", func() bool { return b.next(ctx, "2:new") == 42 })
	if c := s.expect(1); len(c) != 1 || c[0].chat != 55 || !strings.Contains(c[0].text, "лише сповіщення") || len(j.take()) != 0 {
		t.Fatalf("нове підключення має лише сповіщати: %+v", c)
	}

	// An expired or cancelled code finds nobody.
	v = b.StartLink("2:new", Identity{ID: 2, Username: "new_farm_bot"}, true)
	mu.Lock()
	now = now.Add(LinkLife + time.Second)
	mu.Unlock()
	s.add("2:new", said(50, 88, 88, v.Command))
	until(t, "прострочений код", func() bool { return b.next(ctx, "2:new") == 51 })
	if c := s.expect(1); stage() != "expired" || len(c) != 1 || !strings.Contains(c[0].text, "застарів") {
		t.Fatal(stage(), c)
	}
	v = b.StartLink("2:new", Identity{ID: 2, Username: "new_farm_bot"}, true)
	b.CancelLink()
	s.add("2:new", said(60, 88, 88, v.Command))
	until(t, "скасований код", func() bool { return b.next(ctx, "2:new") == 61 })
	if _, any := b.Link(); any || len(s.take()) != 0 {
		t.Fatal("скасований код спрацював")
	}
	if s.most != 1 {
		t.Fatal("одного бота читали одночасно", s.most)
	}
}
