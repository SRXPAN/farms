package db

import (
	"path/filepath"
	"testing"
	"time"

	"farms/migrations"
)

// The copy is older than the last posts. None of them may go out a second time, the later queue stays as it was.
func TestRestoreHoldsPostsThatMayBeOnline(t *testing.T) {
	ctx, dir, now := t.Context(), t.TempDir(), time.Now()
	s, err := Open(filepath.Join(dir, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBrand(ctx, Brand{Slug: "b", Name: "B", Niche: "n", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.CreateAccount(ctx, PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@b", MaxPostsPerDay: 5}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := s.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for i, slot := range []struct {
		name string
		in   time.Duration
	}{{"overdue", -time.Hour}, {"sent early", 5 * time.Hour}, {"later", 6 * time.Hour}} {
		c, _, err := s.CreateOrGetClip(ctx, SourceClip{SourceID: src.ID, StartMs: int64(i), EndMs: 20000, RecipeID: "r"}, now)
		if err != nil {
			t.Fatal(err)
		}
		v, _, err := s.CreateOrGetVariant(ctx, Variant{ClipID: c.ID, BrandID: b.ID, RecipeID: "r", Language: "uk-UA"}, now)
		if err != nil {
			t.Fatal(err)
		}
		p, _, err := s.CreateOrGetPublication(ctx, Publication{VariantID: v.ID, AccountID: a.ID, Platform: "youtube", ScheduledAt: FormatTime(now.Add(slot.in))}, now)
		if err != nil {
			t.Fatal(err)
		}
		ids[slot.name] = p.ID
	}
	snap := filepath.Join(dir, "copy.db")
	if _, err := s.Writer().ExecContext(ctx, "VACUUM INTO ?", snap); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Writer().ExecContext(ctx, "UPDATE publications SET status='PUBLISHED',commit_point_reached=1 WHERE id=?", ids["sent early"]); err != nil {
		t.Fatal(err)
	}
	for range 2 { // a second restore must not forget what the first one held
		held, err := s.RestoreFromSnapshot(ctx, snap)
		if err != nil || held < 1 {
			t.Fatal(held, err)
		}
	}
	got := map[string]string{}
	for name, id := range ids {
		var status string
		if err := s.Reader().QueryRowContext(ctx, "SELECT status FROM publications WHERE id=?", id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		got[name] = status
	}
	if got["overdue"] != "ACTION_REQUIRED" || got["sent early"] != "ACTION_REQUIRED" || got["later"] != "SCHEDULED" {
		t.Fatal(got)
	}
	due, err := s.ListDueAutoPublications(ctx, "", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range due {
		if d.Detail.ID != ids["later"] {
			t.Fatal("may go out again:", d.Detail.ID)
		}
	}
}
