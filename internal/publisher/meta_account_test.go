package publisher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/meta"
)

// «Повторити» after a refused container must create a new one: the old container never becomes ready again.
func TestMetaRetryStartsOver(t *testing.T) {
	ctx := context.Background()
	s, p, _ := metaFixture(t, "instagram")
	publicMeta(t, s.Store, p.AccountID)
	fm := &fakeMetaClient{statuses: []string{"ERROR", "FINISHED"}, name: "Official"}
	s.metaFactory = func(string) (metaClient, error) { return fm, nil }
	if _, err := s.Run(ctx, Options{Publication: p.ID}); err == nil {
		t.Fatal("очікувалася відмова")
	}
	if err := s.Store.ResolvePublication(ctx, p.ID, "retry", "", "", s.now()); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Run(ctx, Options{Publication: p.ID}); err != nil || r.Published != 1 || fm.created != 2 {
		t.Fatal(r, err, fm.created)
	}
}

func TestThreadsHasItsOwnKey(t *testing.T) {
	c := config.Config{Extras: map[string]string{"THREADS_ACCESS_TOKEN": "threads-key", "THREADS_USER_ID": "26"}}
	if _, err := meta.New(c, "threads"); err != nil {
		t.Fatal(err, errors.Is(err, meta.ErrDisabled))
	}
}

func scheduled(t *testing.T, s Service, id string) (status, reason string) {
	t.Helper()
	if err := s.Store.Reader().QueryRow("SELECT status, coalesce(error_reason,'') FROM publications WHERE id=?", id).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	return status, reason
}

// Another account stops the queue of the channel until the owner has looked at it. Videos in progress wait as well.
func TestMetaStopsAfterTheAccountChanges(t *testing.T) {
	ctx := context.Background()
	s, p, now := metaFixture(t, "instagram")
	publicMeta(t, s.Store, p.AccountID)
	fm := &fakeMetaClient{name: "someone.else", user: "200", statuses: []string{"IN_PROGRESS"}}
	s.metaFactory = func(string) (metaClient, error) { return fm, nil }
	if _, err := s.Run(ctx, Options{}); !errors.Is(err, ErrOtherAccount) || fm.created != 0 {
		t.Fatal(err, fm.created)
	}
	if status, reason := scheduled(t, s, p.ID); status != "SCHEDULED" || !strings.Contains(reason, "@someone.else замість @official") {
		t.Fatal(status, reason)
	}
	// The word of the owner lets it go on, the name is not asked again.
	if err := s.Store.TieMetaChannel(ctx, "instagram", db.MetaChannel{Account: p.AccountID, User: "200"}, now); err != nil {
		t.Fatal(err)
	}
	asked := fm.asked
	if _, err := s.Run(ctx, Options{}); err != nil || fm.created != 1 || fm.asked != asked {
		t.Fatal(err, fm.created, fm.asked)
	}
	n, err := s.Store.LoosenMetaChannel(ctx, "instagram", "Акаунт змінено", now)
	if status, _ := scheduled(t, s, p.ID); err != nil || n != 1 || status != "ACTION_REQUIRED" {
		t.Fatal(n, err, status)
	}
	if r, err := s.Run(ctx, Options{}); err != nil || r.Due != 0 || fm.published != 0 || fm.created != 1 {
		t.Fatal(r, err, fm.published, fm.created)
	}
}

// Nothing is created at the platform before it can download the video. The reason stays next to the post.
func TestMetaWaitsForTheVideo(t *testing.T) {
	ctx := context.Background()
	s, p, _ := metaFixture(t, "threads")
	publicMeta(t, s.Store, p.AccountID)
	shelf := t.TempDir()
	s.Config.Extras["META_MEDIA_DIR"] = shelf
	file := filepath.Join(s.Root, "temp", "ready", "video.mp4")
	if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o755), os.WriteFile(file, []byte("video"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.Writer().ExecContext(ctx, "UPDATE variants SET video_path=? WHERE id=?", file, p.VariantID); err != nil {
		t.Fatal(err)
	}
	fm := &fakeMetaClient{name: "official", video: meta.ErrNoVideo}
	s.metaFactory = func(string) (metaClient, error) { return fm, nil }
	if _, err := s.Run(ctx, Options{}); !errors.Is(err, meta.ErrNoVideo) || fm.created != 0 {
		t.Fatal(err, fm.created)
	}
	put := filepath.Join(shelf, p.ID, "video.mp4")
	if raw, err := os.ReadFile(put); err != nil || string(raw) != "video" {
		t.Fatal("відео не лягло в папку сховища", err)
	}
	if r, err := s.Run(ctx, Options{}); err != nil || r.Due != 0 {
		t.Fatal("повтор раніше часу", r, err)
	}
	fm.video = nil
	at := s.now().Add(11 * time.Minute)
	s.now = func() time.Time { return at }
	if r, err := s.Run(ctx, Options{}); err != nil || r.Published != 1 {
		t.Fatal(r, err)
	}
	if _, err := os.Stat(filepath.Dir(put)); !os.IsNotExist(err) {
		t.Fatal("відео лишилося у сховищі", err)
	}
	if status, reason := scheduled(t, s, p.ID); status != "PUBLISHED" || reason != "" {
		t.Fatal(status, reason)
	}
}
