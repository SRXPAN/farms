package db

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/models"
	"farms/migrations"
)

func ptr[T any](v T) *T { return &v }

func TestSourceStateNeverCallsAFailureReady(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	past, future := FormatTime(now.Add(-time.Hour)), FormatTime(now.Add(time.Hour))
	for _, c := range []struct {
		name, status, code string
		retry              *string
		state              string
		overdue            bool
	}{
		{"new", "PENDING", "", nil, SourceQueued, false},
		{"downloaded", "TRIAGED", "", nil, SourceQueued, false},
		{"downloading", "DOWNLOADING", "", nil, SourceProcessing, false},
		{"second attempt keeps its old error", "TRANSCRIBING", "TRANSIENT_ERROR", &past, SourceProcessing, false},
		{"done", "CLIPPED", "", nil, SourceReady, false},
		{"stopped", "QUARANTINE", "TRANSIENT_ERROR", nil, SourceFailed, false},
		{"rejected", "FAILED", "INVALID_MEDIA", nil, SourceFailed, false},
		{"waits for a retry", "TRIAGED", "TRANSIENT_ERROR", &future, SourceFailed, false},
		{"the James May case", "TRIAGED", "TRANSIENT_ERROR", &past, SourceFailed, true},
	} {
		src := Source{Status: c.status, NextRetryAt: c.retry}
		if c.code != "" {
			src.ErrorCode = &c.code
		}
		if state, overdue := sourceState(src, now); state != c.state || overdue != c.overdue {
			t.Errorf("%s: %s %v, want %s %v", c.name, state, overdue, c.state, c.overdue)
		}
	}
	sum := SummarizeSources([]Source{{State: SourceReady}, {State: SourceFailed, RetryOverdue: true}, {State: SourceQueued},
		{State: SourceProcessing}, {State: SourceReady, OriginPlatform: TopicOrigin}})
	if sum != (SourceSummary{Total: 4, Queued: 1, Processing: 1, Ready: 1, Failed: 1, RetryOverdue: 1}) {
		t.Fatalf("summary: %+v", sum)
	}
}

// Drives a video through the real failure path: the list, the overdue query and the retry must agree.
func TestOverdueImportIsRetriedOnlyWhenIdle(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigratedTestStore(t)
	now := time.Now().UTC()
	src, _, err := s.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", now)
	if err != nil || src.State != SourceQueued {
		t.Fatal(src.State, err)
	}
	if ok, err := s.ClaimJob(ctx, TableSources, src.ID, "PENDING", "DOWNLOADING", "boot", now); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if n, err := s.RetryFailedSources(ctx, []string{src.ID}, now); err != nil || n != 0 {
		t.Fatalf("a running import must not be reset: %d %v", n, err)
	}
	if _, err := s.RecordFailure(ctx, TableSources, src.ID, "DOWNLOADING", models.CoreErrTransient, "watchdog", now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListImports(ctx)
	if err != nil || len(list) != 1 || list[0].State != SourceFailed || !list[0].RetryOverdue {
		t.Fatalf("%+v %v", list, err)
	}
	if due, err := s.OverdueSources(ctx, now); err != nil || !due[src.ID] {
		t.Fatal(due, err)
	}
	if n, err := s.RetryFailedSources(ctx, []string{src.ID}, now); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if got, err := s.GetSource(ctx, src.ID); err != nil || got.State != SourceQueued || got.RetryOverdue || got.ErrorCode != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestDonorLimitTakesTheLoosestReceiver(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigratedTestStore(t)
	now := time.Now().UTC()
	brand := func(slug string) string {
		b, err := s.CreateBrand(ctx, Brand{Name: slug, Slug: slug, Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
		if err != nil {
			t.Fatal(err)
		}
		return b.ID
	}
	save := func(id, raw string) error {
		return s.ApplyStudioPatch(ctx, id, StudioPatch{Sources: []byte(raw)}, now)
	}
	limit := func(source string, want int) {
		t.Helper()
		if got, err := s.DonorLimit(ctx, source, 45); err != nil || got != want {
			t.Fatalf("limit %d, want %d (%v)", got, want, err)
		}
	}
	src, _, err := s.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}
	limit(src.ID, 45) // no brands yet
	a := brand("a")
	limit(src.ID, 45) // never chosen: the limit of .env
	for _, bad := range []string{`{"max_donor_min":20}`, `{"poll_every_min":7}`, `{"auto_process_new":"yes"}`} {
		if save(a, bad) == nil {
			t.Fatal("accepted", bad)
		}
	}
	if err := save(a, `{"max_donor_min":15}`); err != nil {
		t.Fatal(err)
	}
	limit(src.ID, 15)
	b := brand("b")
	if err := save(b, `{"max_donor_min":30}`); err != nil {
		t.Fatal(err)
	}
	limit(src.ID, 30)
	if err := save(b, `{"max_donor_min":0}`); err != nil {
		t.Fatal(err)
	}
	limit(src.ID, 0)

	// A video of a donor channel obeys only the brands that follow the channel.
	id, err := s.AddChannel(ctx, a, "https://www.youtube.com/@donor", 180)
	if err != nil {
		t.Fatal(err)
	}
	donor, _, err := s.AddChannelSource(ctx, "https://www.youtube.com/watch?v=9bZkp7q19f0", Channel{ID: id, Brand: a, Platform: "youtube"}, now)
	if err != nil {
		t.Fatal(err)
	}
	limit(donor.ID, 15)

	// The switch keeps new videos of the donor for the operator, the partial save keeps the limit.
	if work, err := s.SubscribedWork(ctx, now); err != nil || !work[donor.ID] {
		t.Fatal(work, err)
	}
	if err := save(a, `{"auto_process_new":false,"poll_every_min":0}`); err != nil {
		t.Fatal(err)
	}
	if work, err := s.SubscribedWork(ctx, now); err != nil || work[donor.ID] {
		t.Fatal(work, err)
	}
	limit(donor.ID, 15)
	if ch, err := s.Channels(ctx); err != nil || len(ch) != 1 || ch[0].Minutes != 0 {
		t.Fatal(ch, err)
	}
}

func TestCustomFeedAddress(t *testing.T) {
	for raw, want := range map[string]string{
		" example.com/rss ":                "https://example.com/rss",
		"HTTP://Example.com/Feed.xml#top":  "http://example.com/Feed.xml",
		"https://news.example.com/?f=rss2": "https://news.example.com/?f=rss2",
		"":                                 "", "ftp://example.com/rss": "", "https://user:pw@example.com/rss": "",
		"http://127.0.0.1/rss": "", "http://[::1]/rss": "", "http://localhost/rss": "", "http://nas.local/rss": "", "not a url": "",
	} {
		if got, err := CleanFeedURL(raw); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", raw, got, err)
		}
	}
	ctx := context.Background()
	s, _ := openMigratedTestStore(t)
	now := time.Now().UTC()
	b, err := s.CreateBrand(ctx, Brand{Name: "B", Slug: "b", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"example.com/rss", "https://example.com/rss", "https://example.com/other"} {
		if _, err := s.AddBrandFeed(ctx, b.ID, FeedCustom, target, "", 0, now); err != nil {
			t.Fatal(target, err)
		}
	}
	if _, err := s.AddBrandFeed(ctx, b.ID, "google_trends_rss", "", "US", 0, now); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListBrandFeeds(ctx)
	custom := 0
	for _, f := range list {
		if f.Provider == FeedCustom {
			custom++
		}
	}
	if err != nil || len(list) != 3 || custom != 2 {
		t.Fatalf("%+v %v", list, err)
	}
}

// The upgrade keeps feeds, donors and failed imports of a farm that ran before 0033.
func TestUpgradeToSourceSettings(t *testing.T) {
	ctx := context.Background()
	old := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name < "0033" {
			raw, err := migrations.FS.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			old[name] = &fstest.MapFile{Data: raw}
		}
	}
	s, err := Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(ctx, old); err != nil {
		t.Fatal(err)
	}
	const ts = "2026-12-01T10:00:00.000Z"
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,created_at,updated_at) VALUES('b1','b1','B','n','en-US','US','UTC',?1,?1)`,
		`INSERT INTO brand_feeds(id,brand_id,provider,target,geo,poll_interval_min,created_at,updated_at) VALUES('feed_1','b1','hackernews','ai','US',60,?1,?1)`,
		`INSERT INTO source_channels(id,brand_id,platform,channel_url,poll_interval_min) SELECT 'ch_1','b1','youtube','https://www.youtube.com/@a/videos',90 WHERE ?1<>''`,
		`INSERT INTO sources(id,origin_platform,external_id,url,status,error_code,next_retry_at,created_at,updated_at) VALUES('src_1','youtube','x','https://youtu.be/x','TRIAGED','TRANSIENT_ERROR',?1,?1,?1)`,
	} {
		if _, err := s.Writer().Exec(q, ts); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		if err := s.MigrateFS(ctx, migrations.FS); err != nil {
			t.Fatal(err)
		}
	}
	feeds, err := s.ListBrandFeeds(ctx)
	if err != nil || len(feeds) != 1 || feeds[0].Provider != "hackernews" || feeds[0].PollIntervalMin != 60 {
		t.Fatalf("%+v %v", feeds, err)
	}
	ch, err := s.Channels(ctx)
	if err != nil || len(ch) != 1 || ch[0].Minutes != 90 {
		t.Fatalf("%+v %v", ch, err)
	}
	if v, err := s.GetSourceSettings(ctx, "b1"); err != nil || v.MaxDonorMin != nil || v.PollEveryMin != nil || !v.AutoProcessNew {
		t.Fatalf("%+v %v", v, err)
	}
	if list, err := s.ListImports(ctx); err != nil || len(list) != 1 || list[0].State != SourceFailed || !list[0].RetryOverdue {
		t.Fatalf("%+v %v", list, err)
	}
}
