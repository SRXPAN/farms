package publisher

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

// The list of the pass is read once, the uploads take minutes. What a person does with the plan meanwhile is stronger.
func TestAChangedPlanStopsTheRunningPass(t *testing.T) {
	ctx := context.Background()
	const later = "2026-01-04T12:00:00.000Z"
	for name, change := range map[string]string{
		"moved":     "UPDATE publications SET scheduled_at='" + later + "' WHERE id=?",
		"cancelled": "UPDATE publications SET status='CANCELLED' WHERE id=?",
		"new text":  "UPDATE publications SET caption_text='Новий текст' WHERE id=?",
	} {
		s, first, _ := fixture(t, "youtube")
		rows, err := s.Store.ListBrowserPublications(ctx, "SCHEDULED")
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		old := s.now().AddDate(0, 0, -20)
		other, err := s.Store.CreateAccount(ctx, db.PlatformAccount{ID: "acct_other", BrandID: rows[0].BrandID, Handle: "@other", Platform: "youtube", MaxPostsPerDay: 1}, old)
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Store.ConfigurePublisher(ctx, other.ID, db.PublisherSettings{Mode: "camoufox"}); err != nil {
			t.Fatal(err)
		}
		if err = s.Store.SetSession(ctx, other.ID, "ACTIVE", ""); err != nil {
			t.Fatal(err)
		}
		second, _, err := s.Store.CreateOrGetPublication(ctx, db.Publication{VariantID: rows[0].VariantID, AccountID: other.ID, Platform: "youtube", ScheduledAt: db.FormatTime(s.now().AddDate(0, 0, -5))}, old)
		if err != nil {
			t.Fatal(err)
		}
		var sent []string
		s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
			if sent = append(sent, filepath.Base(q.profile)); len(sent) == 1 {
				if _, err := s.Store.Writer().Exec(change, second.ID); err != nil {
					t.Fatal(err)
				}
			}
			return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXc" + string(rune('a'+len(sent)))}, q.commit(ctx)
		}
		r, err := s.Run(ctx, Options{})
		if err != nil || r.Published != 1 || r.Blocked != 1 || len(sent) != 1 || sent[0] != first {
			t.Errorf("%s: the old plan went out: %+v %v %v", name, r, sent, err)
		}
	}
}

// The same rule on the official way: the container is made while the post is moved, and it is not published.
func TestAMovedPostIsNotGivenToMeta(t *testing.T) {
	ctx := context.Background()
	s, p, now := metaFixture(t, "instagram")
	publicMeta(t, s.Store, p.AccountID)
	fm := &fakeMetaClient{statuses: []string{"FINISHED"}, name: "Official"}
	later := db.FormatTime(now.Add(72 * time.Hour))
	s.metaFactory = func(string) (metaClient, error) {
		if _, err := s.Store.Writer().Exec("UPDATE publications SET scheduled_at=? WHERE id=?", later, p.ID); err != nil {
			t.Fatal(err)
		}
		return fm, nil
	}
	if r, err := s.Run(ctx, Options{}); err != nil || r.Published != 0 {
		t.Fatal("the old plan went out", r, err)
	}
	if status, _ := scheduled(t, s, p.ID); status != "SCHEDULED" {
		t.Fatal(status)
	}
	if _, ok, err := s.Store.GetMetaContainer(ctx, p.ID); ok || err != nil {
		t.Fatal("a container is left behind", err)
	}
}
