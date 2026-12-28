package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func recorder(t *testing.T, quiet string) (*Bot, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var texts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&p)
		mu.Lock()
		texts = append(texts, p.Text)
		mu.Unlock()
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(srv.Close)
	b := FromConfig(config.Config{TelegramBotToken: "secret", TelegramChatID: "77", Extras: map[string]string{"TELEGRAM_QUIET_MODE": quiet}})
	b.base = srv.URL
	return b, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(texts)
	}
}

func TestQuietModeKeepsCriticalAlerts(t *testing.T) {
	ctx := context.Background()
	keys := []string{"disk", "shield:acc", "publisher:p1", "publisher:recovery", "qc:v1", "device:d1", "backup", "budget", "collector", "digest", "posted:p1", "video:v1", "failed:v1", "auto:t1", "generate:t1", "tts", "llm", "autopilot:topics"}
	for quiet, want := range map[string]int{"true": 10, "false": len(keys), "": len(keys), "broken": len(keys)} {
		b, texts := recorder(t, quiet)
		for _, key := range keys {
			b.Notify(ctx, key, key, "")
		}
		if got := texts(); !slices.Equal(got, keys[:want]) {
			t.Errorf("quiet=%q: %v", quiet, got)
		}
		if err := b.Send(ctx, "report"); err != nil || !slices.Equal(texts(), append(slices.Clone(keys[:want]), "report")) {
			t.Errorf("quiet=%q: the report was not delivered: %v", quiet, err)
		}
	}
	if (*Bot)(nil).Send(ctx, "x") == nil {
		t.Error("a disabled bot must not report a delivery")
	}
}

func TestFailedQualityControlIsReported(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	s, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	brand, err := s.CreateBrand(ctx, db.Brand{Name: "B", Slug: "b", MarketCountry: "US", TargetTimezone: "UTC", Language: "en-US", Niche: "n"}, now)
	if err != nil {
		t.Fatal(err)
	}
	topic, err := s.CreateTopic(ctx, brand.ID, "GTA 6", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, verdict := range []string{db.QCFailed, db.QCPassed} {
		v, err := s.CreateTopicVideo(ctx, topic, "", `{"hook_text":"Hook"}`, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Writer().Exec("UPDATE variants SET status='VALIDATING' WHERE id=?", v.ID); err != nil {
			t.Fatal(err)
		}
		if _, err = s.CompleteVariantQC(ctx, v.ID, verdict, true, `{"reasons":["немає аудіодоріжки"]}`, 40, now); err != nil {
			t.Fatal(err)
		}
	}
	for quiet, want := range map[string]int{"true": 1, "false": 2} {
		b, texts := recorder(t, quiet)
		if err = b.Changes(ctx, s, now.Add(-time.Minute)); err != nil || len(texts()) != want {
			t.Fatal(quiet, texts(), err)
		}
		if !slices.ContainsFunc(texts(), func(m string) bool {
			return strings.HasPrefix(m, "QC FAIL") && strings.Contains(m, "немає аудіодоріжки")
		}) {
			t.Fatal(texts())
		}
	}
}

func TestSenderAllowedPrivateAndGroupChats(t *testing.T) {
	priv := FromConfig(config.Config{TelegramBotToken: "secret", TelegramChatID: "77"})
	if !priv.now().senderAllowed(77) || priv.now().senderAllowed(999) || priv.now().senderAllowed(0) {
		t.Fatalf("unexpected private chat senderAllowed defaults")
	}
	privAllow := FromConfig(config.Config{
		TelegramBotToken: "secret",
		TelegramChatID:   "77",
		Extras:           map[string]string{"TELEGRAM_ALLOWED_USER_IDS": "101, 202"},
	})
	if !privAllow.now().senderAllowed(101) || !privAllow.now().senderAllowed(202) || privAllow.now().senderAllowed(77) || privAllow.now().senderAllowed(999) {
		t.Fatalf("unexpected private allowlisted senderAllowed behavior")
	}

	grpAllow := FromConfig(config.Config{
		TelegramBotToken: "secret",
		TelegramChatID:   "-100123456",
		Extras:           map[string]string{"TELEGRAM_ALLOWED_USER_IDS": "101, 202"},
	})
	if !grpAllow.now().senderAllowed(101) || !grpAllow.now().senderAllowed(202) || grpAllow.now().senderAllowed(303) || grpAllow.now().senderAllowed(0) || grpAllow.now().senderAllowed(-100123456) {
		t.Fatalf("unexpected group allowlisted senderAllowed behavior")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer srv.Close()
	grpAllow.base = srv.URL

	var ran []int64
	for _, tc := range []struct {
		sender int64
		raw    string
	}{
		{303, `{"message":{"chat":{"id":-100123456},"from":{"id":303},"text":"/status"}}`},
		{303, `{"callback_query":{"id":"cb1","from":{"id":303},"message":{"chat":{"id":-100123456}},"data":"approve v1"}}`},
		{101, `{"message":{"chat":{"id":-100123456},"from":{"id":101},"text":"/status"}}`},
		{202, `{"callback_query":{"id":"cb2","from":{"id":202},"message":{"chat":{"id":-100123456}},"data":"approve v1"}}`},
	} {
		var u update
		if err := json.Unmarshal([]byte(tc.raw), &u); err != nil {
			t.Fatal(err)
		}
		grpAllow.handle(context.Background(), u, func(_ context.Context, _ string, _ []string) string {
			ran = append(ran, tc.sender)
			return "ok"
		})
	}
	if !slices.Equal(ran, []int64{101, 202}) {
		t.Fatalf("expected only allowlisted group senders [101 202], got %v", ran)
	}
}
