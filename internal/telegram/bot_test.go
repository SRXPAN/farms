package telegram

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func store(t *testing.T) *db.Store {
	t.Helper()
	s, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err = s.MigrateFS(context.Background(), migrations.FS); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestIncompleteSettingsKeepTheBotOff(t *testing.T) {
	if New("", "77") != nil || New("x", "") != nil || New("x", "0") != nil || New("x", "@name") != nil {
		t.Fatal("incomplete credentials enabled bot")
	}
	if FromConfig(settings("1:secret", "77", "TELEGRAM_API_URL", "https://api.example.com")) != nil {
		t.Fatal("ключ пішов би на чужу адресу")
	}
}

// Every reason has its own words, and none of them repeats the key, the address or the answer.
func TestReasonsAreToldApart(t *testing.T) {
	ctx, s := context.Background(), newSim(t)
	b := FromConfig(settings("1:secret", "77"))
	b.At(s.URL)
	for want, answer := range map[FaultKind]struct {
		status int
		text   string
	}{
		BadToken: {401, "Unauthorized 1:secret"}, Blocked: {403, "Forbidden: bot was blocked by the user"}, NoChat: {400, "Bad Request: chat not found"},
		Conflict: {409, "Conflict: terminated by other getUpdates request"}, Webhook: {409, "Conflict: can't use getUpdates method while webhook is active"},
		Limit: {429, "Too Many Requests"}, Unsure: {-1, ""}, Odd: {400, "Bad Request: message is too long"},
	} {
		s.set(func(string, string) (int, string) { return answer.status, answer.text })
		err := b.Send(ctx, "звіт 1:secret")
		if KindOf(err) != want || err.Error() != words[want] || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", want, err)
		}
	}
	for _, c := range s.take() {
		if strings.Contains(c.text, "secret") || c.chat != 77 {
			t.Fatalf("%+v", c)
		}
	}
	s.set(func(string, string) (int, string) { return 403, "blocked" })
	_ = b.Send(ctx, "x")
	if st := b.State(); st.Kind != Blocked || !strings.HasPrefix(b.Status(), "помилка") {
		t.Fatal(st)
	}
	s.set(nil)
	if err := b.Send(ctx, "x"); err != nil || b.State().Kind != waiting {
		t.Fatal(err, b.State())
	}
	s.Close()
	if err := b.Send(ctx, "x"); KindOf(err) != Offline {
		t.Fatal(err)
	}
}

// A message that may have arrived is not sent again.
func TestNoSecondCopyOfAnUnconfirmedMessage(t *testing.T) {
	ctx, s := context.Background(), newSim(t)
	b := FromConfig(settings("1:secret", "77"))
	b.At(s.URL)
	s.set(func(string, string) (int, string) { return -1, "" })
	b.Notify(ctx, "disk", "мало місця", "")
	if wait := time.Until(b.sent["disk"]); wait < 9*time.Minute {
		t.Fatal("повтор без відповіді через", wait)
	}
	s.set(func(string, string) (int, string) { return 403, "" })
	b.Notify(ctx, "backup", "збій", "")
	if wait := time.Until(b.sent["backup"]); wait > time.Minute {
		t.Fatal("відмову варто повторити раніше ніж через", wait)
	}
}

func TestChosenEvents(t *testing.T) {
	ctx := context.Background()
	for muted, want := range map[string]string{
		"": "disk video:1 posted:1 failed:1 auto:1", "videos,posts": "disk failed:1 auto:1",
		"videos,posts,failures,autopilot": "disk", "disk": "disk video:1 posted:1 failed:1 auto:1",
	} {
		s := newSim(t)
		b := FromConfig(settings("1:secret", "77", "TELEGRAM_MUTED_EVENTS", muted))
		b.At(s.URL)
		for _, key := range []string{"disk", "video:1", "posted:1", "failed:1", "auto:1"} {
			b.Notify(ctx, key, key, "")
		}
		var got []string
		for _, c := range s.take() {
			got = append(got, c.text)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%q: %v", muted, got)
		}
	}
	for _, name := range config.TelegramEvents {
		if len(groups[name]) == 0 {
			t.Error("порожня група подій", name)
		}
	}
}
