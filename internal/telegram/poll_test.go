package telegram

import (
	"context"
	"slices"
	"testing"
	"time"

	"farms/internal/config"
)

func TestRestartRepeatsNothing(t *testing.T) {
	s, keep, j := newSim(t), store(t), &journal{}
	cfg := settings("1:secret", "77", people, "77:control")
	run := func() (*Bot, func()) {
		ctx, cancel := context.WithCancel(context.Background())
		b := Live(func() (config.Config, error) { return cfg, nil }).Keep(keep)
		b.At(s.URL)
		done := make(chan struct{})
		go func() { b.Poll(ctx, j.desk()); close(done) }()
		return b, func() { cancel(); <-done }
	}
	s.add("1:secret", said(10, 12, 12, "/status"), said(11, 77, 77, "/status"), said(12, 77, 77, "/cleanup"))
	b, stop := run()
	var yes string
	until(t, "запитання перед дією", func() bool {
		for _, c := range s.take() {
			if len(c.buttons) > 0 {
				yes = c.buttons[0].Data
			}
		}
		return yes != "" && b.Status() == "активний"
	})
	stop()
	if ran := j.take(); !slices.Equal(ran, []string{"/status"}) {
		t.Fatal(ran)
	}
	// The server gives the same messages again, as it does when the last wait was cut off.
	s.add("1:secret", said(10, 12, 12, "/status"), said(11, 77, 77, "/status"), said(12, 77, 77, "/cleanup"), press(13, 77, 77, yes))
	_, stop = run()
	var told []call
	until(t, "відповідь на стару кнопку", func() bool { told = append(told, s.take()...); return len(told) > 0 })
	stop()
	if ran := j.take(); len(ran) != 0 || len(told) != 1 || told[0].method != "answerCallbackQuery" {
		t.Fatal(ran, told)
	}
}

func TestReaderGivesWayAndComesBack(t *testing.T) {
	s, j := newSim(t), &journal{}
	b := FromConfig(settings("1:secret", "77", people, "77:view"))
	b.At(s.URL)
	asked := 0
	conflict := true
	s.set(func(_, method string) (int, string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if method == "getUpdates" && conflict {
			asked++
			return 409, "Conflict: terminated by other getUpdates request"
		}
		return 0, ""
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Poll(ctx, j.desk()); close(done) }()
	defer func() { cancel(); <-done }()
	until(t, "стан конфлікту", func() bool { return b.State().Kind == Conflict })
	time.Sleep(300 * time.Millisecond)
	s.mu.Lock()
	if asked != 1 {
		t.Errorf("за паузу бот питав %d разів", asked)
	}
	conflict = false
	s.mu.Unlock()
	if b.Send(ctx, "звіт") != nil {
		t.Error("сповіщення мають іти й без команд")
	}
	s.add("1:secret", said(5, 77, 77, "/status"))
	b.Refresh()
	until(t, "повернення читача", func() bool { return len(j.take()) == 1 && b.State().Kind == "" })
}

func TestPatience(t *testing.T) {
	for _, tc := range []struct {
		err       error
		conflicts int
		want      time.Duration
	}{
		{&Fault{Kind: Conflict}, 1, 30 * time.Second}, {&Fault{Kind: Conflict}, 2, 5 * time.Minute}, {&Fault{Kind: Webhook}, 0, 5 * time.Minute},
		{&Fault{Kind: Limit, Wait: 42 * time.Second}, 0, 42 * time.Second}, {&Fault{Kind: Offline}, 0, 5 * time.Second},
	} {
		if got := patience(tc.err, KindOf(tc.err), tc.conflicts); got != tc.want {
			t.Error(tc, got)
		}
	}
}
