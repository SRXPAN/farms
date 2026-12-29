package publisher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/migrations"
)

func fixture(t *testing.T, platform string) (Service, string, string) {
	ctx := context.Background()
	root := t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err = s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -10)
	b, err := s.CreateBrand(ctx, db.Brand{Slug: "test", Name: "B", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, old)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: platform, Handle: "@test", MaxPostsPerDay: 1}, old)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := s.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", old)
	if err != nil {
		t.Fatal(err)
	}
	clip, _, err := s.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 20000, RecipeID: "r"}, old)
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "r", Language: "en-US"}, old)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := s.CreateOrGetPublication(ctx, db.Publication{VariantID: v.ID, AccountID: a.ID, Platform: platform, ScheduledAt: db.FormatTime(old)}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.ConfigurePublisher(ctx, a.ID, db.PublisherSettings{Mode: "camoufox"}); err != nil {
		t.Fatal(err)
	}
	if err = s.SetSession(ctx, a.ID, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "temp")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Writer().Exec("UPDATE variants SET status='READY',video_path='temp/video.mp4' WHERE id=?", v.ID); err != nil {
		t.Fatal(err)
	}
	return Service{Root: root, Store: s, LockPath: filepath.Join(root, "data", "factory.lock"), Config: config.Config{DiskMinFreeGB: 1}, now: func() time.Time { return now }}, a.ID, pub.ID
}

type spy struct{ messages []string }

func (n *spy) Notify(_ context.Context, _, msg, _ string) { n.messages = append(n.messages, msg) }

func TestPublish(t *testing.T) {
	for _, tc := range []struct{ platform, vis, state, url string }{
		{"youtube", "private", "PUBLISHED", "https://www.youtube.com/shorts/dQw4w9WgXcQ"},
		{"youtube", "unlisted", "PUBLISHED", "https://www.youtube.com/shorts/dQw4w9WgXcQ"},
		{"tiktok", "public", "PUBLISHED", "https://www.tiktok.com/@test/video/12345"},
		{"tiktok", "draft", "DRAFT_UPLOADED", ""},
	} {
		t.Run(tc.vis, func(t *testing.T) {
			ctx := context.Background()
			s, id, pub := fixture(t, tc.platform)
			n := &spy{}
			s.Bot = n
			calls := 0
			s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
				calls++
				if q.handle != "@test" || q.visibility != tc.vis || q.id != pub || filepath.Base(q.profile) != id {
					t.Fatal("request")
				}
				return outcome{state: tc.state, link: tc.url}, q.commit(ctx)
			}
			r, e := s.Run(ctx, Options{Account: id, DryRun: true})
			if e != nil || r.Due != 1 || calls != 0 {
				t.Fatal(r, e)
			}
			r, e = s.Run(ctx, Options{Account: id, Visibility: tc.vis})
			if e != nil || r.Published+r.Drafts != 1 || calls != 1 {
				t.Fatal(r, e, calls)
			}
			rows, e := s.Store.ListBrowserPublications(ctx, tc.state)
			if e != nil || len(rows) != 1 || rows[0].CommitPointReached != 1 || len(n.messages) != 1 || !strings.Contains(n.messages[0], tc.url) {
				t.Fatal(rows, e, n)
			}
			a, _ := s.Store.PublisherAccount(ctx, id)
			p := rows[0].Publication
			var visibility string
			if err := s.Store.Reader().QueryRow("SELECT studio_visibility FROM publications WHERE id=?", p.ID).Scan(&visibility); err != nil || visibility != tc.vis {
				t.Fatal("lost actual visibility", visibility, err)
			}
			p.CommitPointReached = 0
			if s.allowed(ctx, a, p, 0) == nil {
				t.Fatal("quota")
			}
		})
	}
}

func TestBreaker(t *testing.T) {
	ctx := context.Background()
	s, id, _ := fixture(t, "youtube")
	n := &spy{}
	s.Bot = n
	s.execute = func(_ context.Context, _ string, q request) (outcome, error) {
		if err := os.WriteFile(q.shot, []byte("png"), 0600); err != nil {
			t.Fatal(err)
		}
		return outcome{state: "ACTION_REQUIRED", code: "CAPTCHA", shot: q.shot}, nil
	}
	if _, e := s.Run(ctx, Options{}); e == nil {
		t.Fatal("expected breaker")
	}
	a, e := s.Store.PublisherAccount(ctx, id)
	rows, _ := s.Store.ListBrowserPublications(ctx, "ACTION_REQUIRED")
	if e != nil || len(rows) != 1 || rows[0].ErrorCode == nil || *rows[0].ErrorCode != "CAPTCHA" || a.Session != "ACTION_REQUIRED" || a.Screenshot == "" || len(n.messages) != 1 || !strings.Contains(n.messages[0], a.Screenshot) || !strings.Contains(n.messages[0], id) {
		t.Fatal(a, e, n)
	}
	if r, e := s.Run(ctx, Options{}); e != nil || r.Due != 0 || len(n.messages) != 1 {
		t.Fatal(r, e)
	}
}

func TestBadProxyDoesNotAbortBatch(t *testing.T) {
	ctx := context.Background()
	s, good, pub := fixture(t, "youtube")
	rows, err := s.Store.ListBrowserPublications(ctx, "SCHEDULED")
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	old := s.now().AddDate(0, 0, -20)
	bad, err := s.Store.CreateAccount(ctx, db.PlatformAccount{BrandID: rows[0].BrandID, Handle: "@other", Platform: "tiktok", MaxPostsPerDay: 1}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.ConfigurePublisher(ctx, bad.ID, db.PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_BROKEN"}); err != nil {
		t.Fatal(err)
	}
	if err = s.Store.SetSession(ctx, bad.ID, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXY_BROKEN", "http://never-log-this@bad:0")
	_, _, err = s.Store.CreateOrGetPublication(ctx, db.Publication{VariantID: rows[0].VariantID, AccountID: bad.ID, Platform: "tiktok", ScheduledAt: db.FormatTime(old)}, old)
	if err != nil {
		t.Fatal(err)
	}
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		if q.id != pub || filepath.Base(q.profile) != good {
			t.Fatal("wrong account")
		}
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	r, err := s.Run(ctx, Options{})
	if r.Blocked != 1 || r.Published != 1 || err == nil || !strings.Contains(err.Error(), "PROXY_ERROR") || strings.Contains(err.Error(), "never-log-this") {
		t.Fatal(r, err)
	}
}

func TestUnsupportedVisibilityDoesNotAbortBatch(t *testing.T) {
	ctx := context.Background()
	s, _, good := fixture(t, "youtube")
	rows, err := s.Store.ListBrowserPublications(ctx, "SCHEDULED")
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	old := s.now().AddDate(0, 0, -20) // the broken slot is first in the queue
	bad, err := s.Store.CreateAccount(ctx, db.PlatformAccount{BrandID: rows[0].BrandID, Handle: "@other", Platform: "tiktok"}, old)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Store.ConfigurePublisher(ctx, bad.ID, db.PublisherSettings{Mode: "camoufox"}); err != nil {
		t.Fatal(err)
	}
	p, _, err := s.Store.CreateOrGetPublication(ctx, db.Publication{VariantID: rows[0].VariantID, AccountID: bad.ID, Platform: "tiktok", ScheduledAt: db.FormatTime(old)}, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.Writer().Exec("UPDATE publications SET studio_visibility='unlisted' WHERE id=?", p.ID); err != nil {
		t.Fatal(err)
	}
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		if q.id != good {
			t.Fatal("wrong publication", q.id)
		}
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	r, err := s.Run(ctx, Options{})
	if r.Published != 1 || r.Blocked != 1 || err == nil || !strings.Contains(err.Error(), "видимість") {
		t.Fatal(r, err)
	}
}

func TestLimits(t *testing.T) {
	ctx := context.Background()
	s, id, _ := fixture(t, "youtube")
	a, _ := s.Store.PublisherAccount(ctx, id)
	rows, _ := s.Store.ListBrowserPublications(ctx, "")
	p := rows[0].Publication
	a.Timezone = "Europe/Warsaw"
	a.PostingWindowStart = "13:00"
	a.PostingWindowEnd = "14:00"
	if e := s.allowed(ctx, a, p, 0); e != nil {
		t.Fatal(e)
	}
	a.PostingWindowStart = "13:01"
	if s.allowed(ctx, a, p, 0) == nil {
		t.Fatal("window")
	}
	a.PostingWindowStart = "12:00"
	p.ScheduledAt = db.FormatTime(s.now().Add(time.Second))
	if s.allowed(ctx, a, p, 0) == nil {
		t.Fatal("future")
	}
	lock, e := db.AcquireDaemonLock(s.LockPath)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Release()
	if _, e = s.Run(ctx, Options{}); e == nil {
		t.Fatal("lock")
	}
}

func TestProxy(t *testing.T) {
	t.Setenv("PROXY_TEST", "http://owner:pa%40ss@localhost:1234")
	a := db.PublisherAccount{PlatformAccount: db.PlatformAccount{Platform: "youtube"}, PublisherSettings: db.PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_TEST"}}
	raw, e := proxy(config.Config{}, a)
	if e != nil || raw == "" {
		t.Fatal(e)
	}
	if strings.Contains(events.NewRedactor().Redact(raw+" owner:pa%40ss@server"), "pa%40ss") || strings.Contains(strings.Join(safeEnv(), " "), "pa%40ss") {
		t.Fatal("leak")
	}
	t.Setenv("PROXY_TEST", "http://owner:pa%40ss@localhost:no")
	if _, e = proxy(config.Config{}, a); e == nil || strings.Contains(e.Error(), "pa%40ss") {
		t.Fatal("unsafe error")
	}
}

func TestCrashAfterCommitNeverReplays(t *testing.T) {
	ctx := context.Background()
	s, id, pub := fixture(t, "youtube")
	due, err := s.Store.ListDueAutoPublications(ctx, id, pub)
	if err != nil || len(due) != 1 {
		t.Fatal(due, err)
	}
	p := due[0].Detail.Publication
	ok, err := s.Store.ClaimDelivery(ctx, p, "unlisted", "lost", s.now())
	if err != nil || !ok {
		t.Fatal(err)
	}
	if err = s.Store.MarkPublicationCommitPoint(ctx, pub, s.now()); err != nil {
		t.Fatal(err)
	}
	s.execute = func(context.Context, string, request) (outcome, error) { t.Fatal("replayed"); return outcome{}, nil }
	if r, e := s.Run(ctx, Options{}); e != nil || r.Due != 0 {
		t.Fatal(r, e)
	}
	rows, e := s.Store.ListBrowserPublications(ctx, "ACTION_REQUIRED")
	a, err := s.Store.PublisherAccount(ctx, id)
	if e != nil || err != nil || len(rows) != 1 || rows[0].Visibility != "unlisted" || rows[0].CommitPointReached != 1 || a.Session != "ACTION_REQUIRED" {
		t.Fatal(rows, e, err, a)
	}
	if err = s.Store.ResolvePublication(ctx, pub, "retry", "", "", s.now()); err != nil {
		t.Fatal(err)
	}
	if r, e := s.Run(ctx, Options{}); e != nil || r.Due != 0 {
		t.Fatal(r, e)
	}
	if err = s.Store.SetSession(ctx, id, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		if q.visibility != "unlisted" {
			t.Fatal("lost original visibility")
		}
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	if r, e := s.Run(ctx, Options{}); e != nil || r.Published != 1 {
		t.Fatal(r, e)
	}
}

func TestExportedOnlyWithExplicitSelection(t *testing.T) {
	ctx := context.Background()
	s, id, pub := fixture(t, "youtube")
	if err := s.Store.AdvanceStatus(ctx, db.TablePublications, pub, "SCHEDULED", "EXPORTED", s.now()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Store.ListBrowserPublications(ctx, "EXPORTED")
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	date := rows[0].ScheduledAt[:10]
	dir := filepath.Join(s.Root, "outbox", date, id, pub)
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("video"), 0600); err != nil {
		t.Fatal(err)
	}
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		if filepath.Dir(q.video) != dir {
			t.Fatal(q.video)
		}
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	if r, e := s.Run(ctx, Options{}); e != nil || r.Due != 0 {
		t.Fatal(r, e)
	}
	if r, e := s.Run(ctx, Options{Publication: pub}); e != nil || r.Published != 1 {
		t.Fatal(r, e)
	}
}

func TestShieldBlocksDue(t *testing.T) {
	ctx := context.Background()
	s, id, _ := fixture(t, "youtube")
	if _, e := s.Store.Writer().Exec("UPDATE platform_accounts SET health_status='COOLDOWN' WHERE id=?", id); e != nil {
		t.Fatal(e)
	}
	s.execute = func(context.Context, string, request) (outcome, error) {
		t.Fatal("unexpected browser")
		return outcome{}, nil
	}
	if r, e := s.Run(ctx, Options{}); e != nil || r.Blocked != 1 || r.Due != 0 {
		t.Fatal(r, e)
	}
	if e := s.Store.ResetHealth(ctx, id, s.now()); e != nil {
		t.Fatal(e)
	}
	if r, e := s.Run(ctx, Options{DryRun: true}); e != nil || r.Due != 1 {
		t.Fatal(r, e)
	}
}
