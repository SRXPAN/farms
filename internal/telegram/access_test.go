package telegram

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
)

const people = "TELEGRAM_ALLOWED_USER_IDS"

// Who may do what, without anybody having confirmed anything: no change may be carried out by a command alone.
func TestCommandsNeedAnExplicitPermission(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, chat, list string
		where, from      int64
		text             string
		ran, answered    bool
		says             string
	}{
		{"старі налаштування: власник приватного чату", "77", "", 77, 77, "/cleanup", false, true, "лише сповіщення"},
		{"старі налаштування: перегляд теж за дозволом", "77", "", 77, 77, "/status", false, true, "лише сповіщення"},
		{"чужий приватний чат", "77", "77:control", 8, 8, "/status", false, false, ""},
		{"чужа людина з номером нашого чату", "77", "77:control", 77, 8, "/status", false, false, ""},
		{"група без списку", "-100", "", -100, 303, "/status", false, false, ""},
		{"група, порожній список", "-100", "  ", -100, 303, "/cleanup", false, false, ""},
		{"група, список із помилкою", "-100", "abc", -100, 303, "/cleanup", false, false, ""},
		{"помилка у списку забирає доступ у всіх", "-100", "101:control,abc", -100, 101, "/status", false, false, ""},
		{"учасник групи поза списком", "-100", "101:control", -100, 303, "/status", false, false, ""},
		{"старий список без ролей лише переглядає", "-100", "101", -100, 101, "/status", true, true, "готово"},
		{"старий список без ролей не керує", "-100", "101", -100, 101, "/cleanup", false, true, "лише переглядати"},
		{"перегляд не дає керування", "-100", "101:view", -100, 101, "/approve v1", false, true, "лише переглядати"},
		{"керування питає перед дією", "-100", "101:control", -100, 101, "/approve v1", false, true, "Виконати /approve v1?"},
		{"дозволена людина у своєму чаті", "77", "101:view", 101, 101, "/status", true, true, "готово"},
		{"дозволена людина в чужій групі", "77", "101:control", -555, 101, "/status", false, false, ""},
		{"невідома команда показує перелік", "-100", "101:view", -100, 101, "/format", false, true, "/status"},
		{"звичайний текст", "-100", "101:control", -100, 101, "approve v1", false, false, ""},
	} {
		s, j := newSim(t), &journal{}
		b := FromConfig(settings("1:secret", tc.chat, people, tc.list))
		b.At(s.URL)
		b.handle(ctx, said(1, tc.where, tc.from, tc.text), j.desk())
		calls := s.take()
		if ran := j.take(); (len(ran) > 0) != tc.ran || (len(calls) > 0) != tc.answered || tc.says != "" && !strings.Contains(calls[0].text, tc.says) {
			t.Errorf("%s: виконано %v, відповідь %+v", tc.name, ran, calls)
		}
		if tc.answered && calls[0].chat != tc.where {
			t.Errorf("%s: відповідь пішла в чат %d", tc.name, calls[0].chat)
		}
	}
	bot := said(1, -100, 101, "/status")
	bot.Message.From.IsBot = true
	s, j := newSim(t), &journal{}
	b := FromConfig(settings("1:secret", "-100", people, "101:control"))
	b.At(s.URL)
	b.handle(ctx, bot, j.desk())
	bot.Message.From = nil // a post of a channel
	b.handle(ctx, bot, j.desk())
	if len(j.take())+len(s.take()) != 0 {
		t.Error("бот послухався іншого бота або каналу")
	}
}

func TestChangeIsConfirmedOnce(t *testing.T) {
	ctx, s, j := context.Background(), newSim(t), &journal{}
	cfg := settings("1:secret", "-100", people, "101:control,202:control,303:view")
	b := Live(func() (config.Config, error) { return cfg, nil })
	b.At(s.URL)
	now := time.Now()
	b.clock = func() time.Time { return now }
	d := j.desk()
	ask := func(text string) (yes, no string) {
		t.Helper()
		b.handle(ctx, said(1, -100, 101, text), d)
		c := s.take()
		if len(c) != 1 || len(c[0].buttons) != 2 || len(c[0].buttons[0].Data) > 64 {
			t.Fatalf("%+v", c)
		}
		return c[0].buttons[0].Data, c[0].buttons[1].Data
	}
	tap := func(chat, from int64, data string) string {
		b.handle(ctx, press(2, chat, from, data), d)
		var all []string
		for _, c := range s.take() {
			all = append(all, c.method+" "+c.text)
		}
		return strings.Join(all, " | ")
	}
	none := func(what string) {
		t.Helper()
		if ran := j.take(); len(ran) > 0 {
			t.Fatal(what, ran)
		}
	}

	yes, _ := ask("/approve v1")
	tap(-100, 202, yes)
	none("підтвердила інша людина")
	tap(-100, 303, yes)
	none("підтвердив глядач")
	tap(-100, 999, yes)
	none("підтвердив сторонній")
	tap(101, 101, yes)
	none("підтверджено в іншому чаті")
	tap(-100, 101, "do approve v1")
	tap(-100, 101, "do ")
	none("підроблений код")
	if got := tap(-100, 101, yes); !strings.Contains(got, "editMessageText Виконати /approve v1?\n\nготово") || !slices.Equal(j.take(), []string{"/approve v1"}) {
		t.Fatal(got)
	}
	if got := tap(-100, 101, yes); !strings.Contains(got, "уже виконано") {
		t.Fatal(got)
	}
	none("повторне натискання")

	first, _ := ask("/approve v1")
	second, _ := ask("/approve v1")
	tap(-100, 101, first)
	none("застаріла копія команди")
	tap(-100, 101, second)
	if len(j.take()) != 1 {
		t.Fatal("остання копія мала спрацювати")
	}

	yes, no := ask("/cleanup")
	if got := tap(-100, 101, no); !strings.Contains(got, "Скасовано") {
		t.Fatal(got)
	}
	tap(-100, 101, yes)
	none("після скасування")

	yes, _ = ask("/cleanup")
	now = now.Add(actionLife + time.Second)
	if got := tap(-100, 101, yes); !strings.Contains(got, "Час вийшов") {
		t.Fatal(got)
	}
	none("прострочене підтвердження")

	yes, _ = ask("/cleanup")
	cfg = settings("1:secret", "-100", people, "101:view")
	if got := tap(-100, 101, yes); !strings.Contains(got, "не маєте дозволу") {
		t.Fatal(got)
	}
	cfg = settings("1:secret", "-100")
	tap(-100, 101, yes)
	none("дозвіл відкликано")

	cfg = settings("1:secret", "-100", people, "101:control")
	yes, _ = ask("/cleanup")
	cfg = settings("2:other", "-100", people, "101:control")
	tap(-100, 101, yes)
	none("підключено іншого бота")

	// A button under a message about a video only starts the same question.
	b.handle(ctx, press(9, -100, 101, "approve v7"), d)
	if c := s.take(); len(c) != 2 || !strings.Contains(c[1].text, "Виконати /approve v7?") {
		t.Fatalf("%+v", c)
	}
	none("кнопка під сповіщенням")
}

func TestButtonsOnlyForThoseWhoControl(t *testing.T) {
	for list, want := range map[string]int{"": 0, "101": 0, "101:view": 0, "101:control": 2, "101:control,x": 0} {
		s := newSim(t)
		b := FromConfig(settings("1:secret", "77", people, list))
		b.At(s.URL)
		b.Notify(context.Background(), "video:v1", "Готово", "v1")
		if c := s.take(); len(c) != 1 || len(c[0].buttons) != want {
			t.Errorf("%q: %+v", list, c)
		}
	}
}
