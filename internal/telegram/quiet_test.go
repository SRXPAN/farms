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
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/migrations"
)

func recorder(t *testing.T, quiet string) (*Bot, *[]string) {
	t.Helper()
	var texts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&p)
		texts = append(texts, p.Text)
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	t.Cleanup(srv.Close)
	b := FromConfig(config.Config{TelegramBotToken: "secret", TelegramChatID: "77", Extras: map[string]string{"TELEGRAM_QUIET_MODE": quiet}})
	b.base = srv.URL
	return b, &texts
}

func TestQuietModeKeepsCriticalAlerts(t *testing.T) {
	ctx := context.Background()
	keys := []string{"disk", "shield:acc", "publisher:p1", "publisher:recovery", "qc:v1", "backup", "budget", "collector", "digest", "posted:p1", "video:v1", "failed:v1", "auto:t1", "generate:t1", "tts", "llm", "autopilot:topics"}
	for quiet, want := range map[string]int{"true": 9, "false": len(keys), "": len(keys), "broken": len(keys)} {
		b, texts := recorder(t, quiet)
		for _, key := range keys {
			b.Notify(ctx, key, key, "")
		}
		if len(*texts) != want || !slices.Equal(*texts, keys[:want]) {
			t.Errorf("quiet=%q: %v", quiet, *texts)
		}
		if err := b.Send(ctx, "report"); err != nil || (*texts)[len(*texts)-1] != "report" {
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
		if err = b.Changes(ctx, s, now.Add(-time.Minute)); err != nil || len(*texts) != want {
			t.Fatal(quiet, *texts, err)
		}
		if !slices.ContainsFunc(*texts, func(m string) bool {
			return strings.HasPrefix(m, "QC FAIL") && strings.Contains(m, "немає аудіодоріжки")
		}) {
			t.Fatal(*texts)
		}
	}
}
