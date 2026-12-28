package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func TestCopiesFromTheWindow(t *testing.T) {
	s := connectFarm(t, "")
	shelf := t.TempDir()
	save(t, s, "backup:copy", map[string]string{"BACKUP_COPY_DIR": filepath.Join(shelf, "немає")}, 422)
	save(t, s, "backup:copy", map[string]string{"BACKUP_COPY_DIR": shelf}, 200)
	if body := post(t, s, "/api/backup", map[string]string{}, 200); !strings.Contains(body, "синхронізовано") {
		t.Fatal(body)
	}
	cfg, _ := s.loadConfig()
	if c := s.connection(context.Background(), cfg, "backup:copy"); c.Kind != "ok" || !strings.Contains(c.Detail, "копію збережено") {
		t.Fatal(c)
	}
	for _, place := range []string{"local", "backup:copy"} {
		if body := post(t, s, "/api/maintenance/copies/try", map[string]string{"place": place}, 200); !strings.Contains(body, `"brands"`) {
			t.Fatal(body)
		}
	}
	// The drive is gone: the copy fails aloud, the card says so and the local copy stays.
	if err := os.RemoveAll(shelf); err != nil {
		t.Fatal(err)
	}
	if body := post(t, s, "/api/backup", map[string]string{}, 409); !strings.Contains(body, "недоступна") {
		t.Fatal(body)
	}
	if c := s.connection(context.Background(), cfg, "backup:copy"); c.Kind != "network" || c.WorkedAt == "" {
		t.Fatal(c)
	}

	if s.backupEvery() != 24*time.Hour {
		t.Fatal(s.backupEvery())
	}
	save(t, s, "backup:plan", map[string]string{"BACKUP_EVERY_HOURS": "5"}, 400)
	save(t, s, "backup:plan", map[string]string{"BACKUP_KEEP_COUNT": "0"}, 400)
	save(t, s, "backup:plan", map[string]string{"BACKUP_EVERY_HOURS": "6", "BACKUP_KEEP_COUNT": "30"}, 200)
	if s.backupEvery() != 6*time.Hour {
		t.Fatal(s.backupEvery())
	}
}

// The storage is prepared by one button. The password is created here and never appears in a reply.
func TestResticIsPrepared(t *testing.T) {
	found, _ := filepath.Glob(filepath.Join("..", "..", "tools", "restic", "restic*.exe"))
	if len(found) == 0 {
		t.Skip("restic is not installed in tools/restic")
	}
	exe, _ := filepath.Abs(found[0])
	s := connectFarm(t, "")
	var shown string
	s.desk.show = func(file string) { shown = file }
	post(t, s, "/api/maintenance/copies/password", map[string]string{}, 409)
	repo := filepath.Join(t.TempDir(), "restic")
	body := post(t, s, "/api/maintenance/copies/restic", map[string]any{"check": "backup:restic", "values": map[string]string{"RESTIC_REPOSITORY": repo, "RESTIC_PATH": exe}}, 200)
	file := value(t, s, "RESTIC_PASSWORD_FILE")
	secret, err := os.ReadFile(file)
	if err != nil || len(secret) < 30 || strings.Contains(body, string(secret)) {
		t.Fatal(err, body)
	}
	post(t, s, "/api/maintenance/copies/password", map[string]string{}, 200)
	if shown != file {
		t.Fatal(shown)
	}
	post(t, s, "/api/backup", map[string]string{}, 200)
	if body := post(t, s, "/api/maintenance/copies/try", map[string]string{"place": "backup:restic"}, 200); !strings.Contains(body, `"bytes"`) {
		t.Fatal(body)
	}
	// A second click changes neither the storage nor the password.
	post(t, s, "/api/maintenance/copies/restic", map[string]any{"check": "backup:restic", "values": map[string]string{}}, 200)
	if again, _ := os.ReadFile(file); string(again) != string(secret) {
		t.Fatal("пароль змінився")
	}
}

// The tracker proves both keys. The test link counts no click.
func TestTrackerChecksItsLinks(t *testing.T) {
	s := connectFarm(t, "")
	pull, sign := strings.Repeat("p", 40), strings.Repeat("s", 40)
	f := fake(t, s, pull)
	status := 204
	f.reply = func(r *http.Request, key string) (int, string) {
		if strings.HasPrefix(r.URL.Path, "/r/") {
			if r.Header.Get("Sec-Purpose") != "prefetch" || key != "" {
				t.Error("перевірка схожа на перехід глядача")
			}
			return status, ""
		}
		if key != pull {
			return 401, ""
		}
		return 200, `{"events":[],"more":false}`
	}
	set := map[string]string{"TRACKER_ORIGIN": "https://go.example.com", "TRACKER_PULL_TOKEN": pull, "TRACKER_SIGNING_SECRET": sign}
	if body := save(t, s, "tracker", set, 200); strings.Contains(body, "приймає ваші посилання") {
		t.Fatal(body)
	}
	if _, err := s.opts.Store.CreateBrand(context.Background(), db.Brand{Name: "Б", Slug: "b", Niche: "n", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC", OfferURL: "https://shop.example.com/a"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if body := post(t, s, "/api/integrations/check", map[string]string{"check": "tracker"}, 200); !strings.Contains(body, "приймає ваші посилання") {
		t.Fatal(body)
	}
	status = 404
	if body := post(t, s, "/api/integrations/check", map[string]string{"check": "tracker"}, 200); !strings.Contains(body, "Ключ підпису") || strings.Contains(body, sign) {
		t.Fatal(body)
	}
}
