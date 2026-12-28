package publisher

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

func metaFixture(t *testing.T, platform string) (Service, db.Publication, time.Time) {
	t.Helper()
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	root, store, brand := setupWarmupStore(t, now)
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{
		BrandID: brand.ID, Platform: platform, Handle: "@official", ExecutionMode: "official_api",
		AccountStatus: "ACTIVE", MaxPostsPerDay: 3, PostingWindowStart: "00:00", PostingWindowEnd: "23:59",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := seedReadyPub(t, store, brand.ID, acc.ID, platform, 26, now.Add(-time.Minute))
	svc := Service{Root: root, LockPath: filepath.Join(root, "data", "factory.lock"), Store: store,
		Config:      config.Config{DiskMinFreeGB: 1, Extras: map[string]string{"META_MEDIA_BASE_URL": "https://media.example.com"}},
		metaFactory: func(string) (metaClient, error) { t.Fatal("unexpected external Meta operation"); return nil, nil },
		now:         func() time.Time { return now }}
	return svc, p, now
}

func publicMeta(t *testing.T, store *db.Store, id string) {
	t.Helper()
	if err := store.ConfigurePublisher(context.Background(), id, db.PublisherSettings{Mode: "official_api", Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
}

func TestMetaPrivateNeverGoesPublic(t *testing.T) {
	ctx := context.Background()
	for _, platform := range []string{"instagram", "threads"} {
		t.Run(platform, func(t *testing.T) {
			s, p, now := metaFixture(t, platform)
			// A legacy private default cannot silently become public.
			if r, err := s.Run(ctx, Options{Account: p.AccountID}); err == nil || r.MetaVisibilityBlocked != 1 {
				t.Fatal(r, err)
			}
			publicMeta(t, s.Store, p.AccountID)
			for _, vis := range []string{"private", "unlisted", "draft"} {
				r, err := s.Run(ctx, Options{Publication: p.ID, Visibility: vis})
				if err == nil || r.Due != 0 || r.Blocked != 1 || !strings.Contains(r.String(), "Meta") {
					t.Fatal(vis, r, err)
				}
			}
			if err := s.Store.SaveMetaContainer(ctx, p.ID, "scheduled", "IN_PROGRESS", now, now); err != nil {
				t.Fatal(err)
			}
			if r, err := s.Run(ctx, Options{Visibility: "private"}); err != nil || r.Blocked != 1 || r.Published != 0 {
				t.Fatal(r, err)
			}
			mc, ok, err := s.Store.GetMetaContainer(ctx, p.ID)
			if err != nil || !ok || mc.Status != "IN_PROGRESS" {
				t.Fatal(mc, err)
			}
		})
	}
}

func TestMetaMixedQueueSkipsOnlyIncompatibleChannel(t *testing.T) {
	ctx := context.Background()
	s, p, now := metaFixture(t, "instagram")
	publicMeta(t, s.Store, p.AccountID)
	a := newCamoufoxAccount(t, s.Store, "yt_demo", pBrand(t, s.Store, p.AccountID), "youtube", "@demo", "ACTIVE", nil, 0, 2, now)
	seedReadyPub(t, s.Store, a.BrandID, a.ID, "youtube", 28, now.Add(-time.Minute))
	calls := 0
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		calls++
		if q.visibility != "private" {
			t.Fatal(q.visibility)
		}
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	r, err := s.Run(ctx, Options{Visibility: "private"})
	if err != nil || r.MetaVisibilityBlocked != 1 || r.Published != 1 || calls != 1 {
		t.Fatal(r, err, calls)
	}
}

func pBrand(t *testing.T, s *db.Store, id string) string {
	t.Helper()
	a, err := s.PublisherAccount(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a.BrandID
}

func TestMetaSlotCASAndLostResponse(t *testing.T) {
	ctx := context.Background()
	s, p, now := metaFixture(t, "threads")
	publicMeta(t, s.Store, p.AccountID)
	status := func(next string) {
		t.Helper()
		err := s.Store.WithWriteTx(ctx, func(c *sql.Conn) error {
			_, e := c.ExecContext(ctx, "UPDATE publications SET status=? WHERE id=?", next, p.ID)
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	save := func() error { return s.Store.SaveMetaContainer(ctx, p.ID, "container", "IN_PROGRESS", now, now) }
	status("EXPORTED")
	if r, err := s.Run(ctx, Options{Publication: p.ID, Visibility: "public"}); err == nil || r.Due != 0 {
		t.Fatal(r, err)
	}
	if save() == nil {
		t.Fatal("saved container on exported publication")
	}
	if _, ok, err := s.Store.GetMetaContainer(ctx, p.ID); err != nil || ok {
		t.Fatal(ok, err)
	}
	status("SCHEDULED")
	if err := save(); err != nil {
		t.Fatal(err)
	}
	status("CANCELLED")
	if err := s.Store.FinishMetaPublication(ctx, p.ID, "ext", "PUBLISHED", "PUBLISHED", "", now); err == nil {
		t.Fatal("published cancelled slot")
	}
	if mc, _, err := s.Store.GetMetaContainer(ctx, p.ID); err != nil || mc.Status != "IN_PROGRESS" {
		t.Fatal(mc, err)
	}
	status("PUBLISHING")
	if err := s.Store.BeginMetaSubmit(ctx, p.ID, "container", now); err != nil {
		t.Fatal(err)
	}
	if save() == nil {
		t.Fatal("resurrected a submitted container")
	}
	fm := &fakeMetaClient{}
	s.metaFactory = func(string) (metaClient, error) { return fm, nil }
	r, err := s.Run(ctx, Options{Publication: p.ID})
	var state string
	if e := s.Store.Reader().QueryRow("SELECT status FROM publications WHERE id=?", p.ID).Scan(&state); e != nil {
		t.Fatal(e)
	}
	if err == nil || r.Blocked != 1 || fm.published != 0 || fm.created != 0 || state != "ACTION_REQUIRED" {
		t.Fatal(r, err, fm, state)
	}
}

// Two official channels can come from an older version: neither may send until the owner has chosen one.
func TestMetaRefusesASecondBrandOnTheSameAccount(t *testing.T) {
	ctx := context.Background()
	s, p, now := metaFixture(t, "instagram")
	publicMeta(t, s.Store, p.AccountID)
	other, err := s.Store.CreateBrand(ctx, db.Brand{Name: "Друга", Slug: "second", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Store.CreateAccount(ctx, db.PlatformAccount{BrandID: other.ID, Platform: "instagram", Handle: "@second", ExecutionMode: "official_api",
		AccountStatus: "ACTIVE", MaxPostsPerDay: 3, PostingWindowStart: "00:00", PostingWindowEnd: "23:59"}, now); err != nil {
		t.Fatal(err)
	}
	account, err := s.Store.PublisherAccount(ctx, p.AccountID)
	if err != nil {
		t.Fatal(err)
	}
	// The factory of the fixture fails the test when anything reaches Meta.
	if _, err := s.publishMeta(ctx, account, db.PublicationDetail{Publication: p}); !errors.Is(err, db.ErrOfficialTaken) {
		t.Fatal(err)
	}
}
