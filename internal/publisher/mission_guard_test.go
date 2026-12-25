package publisher

import (
	"context"
	"strings"
	"testing"

	"farms/internal/db"
)

func guardEvents(t *testing.T, s Service, kind string) int {
	t.Helper()
	var n int
	if err := s.Store.Reader().QueryRow(`SELECT count(*) FROM channel_events WHERE kind=?`, kind).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The executor is never started for a channel behind a burned proxy, a banned channel or a video in
// another language. A dry run only counts the item as blocked; a real run journals the hold (or
// sends the foreign video to review) and an explicit publication returns the reason.
func TestGuardKeepsExecutorAwayFromHeldChannels(t *testing.T) {
	ctx := context.Background()
	s, id, pub := fixture(t, "youtube")
	if err := s.Store.ConfigurePublisher(ctx, id, db.PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_TEST_1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetSession(ctx, id, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXY_TEST_1", "http://127.0.0.1:18080")
	calls := 0
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		calls++
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	if err := s.Store.SetProxyStatus(ctx, "PROXY_TEST_1", db.ProxyBurned, "test", s.now()); err != nil {
		t.Fatal(err)
	}
	r, err := s.Run(ctx, Options{DryRun: true})
	if err != nil || r.Blocked != 1 || r.Due != 0 || calls != 0 || guardEvents(t, s, "guard_hold") != 0 {
		t.Fatal("dry run must block without writing", r, err, calls)
	}
	r, err = s.Run(ctx, Options{})
	if err != nil || r.Blocked != 1 || r.Published != 0 || calls != 0 || guardEvents(t, s, "guard_hold") != 1 {
		t.Fatal("burned proxy must hold the job", r, err, calls)
	}
	if _, err = s.Run(ctx, Options{Publication: pub}); err == nil || !strings.Contains(err.Error(), "PROXY_TEST_1 спалений") || calls != 0 {
		t.Fatal("an explicit publication returns the hold reason", err, calls)
	}

	if err = s.Store.SetProxyStatus(ctx, "PROXY_TEST_1", db.ProxyActive, "", s.now()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.MarkChannelBanned(ctx, id, "strike", s.now()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Run(ctx, Options{Publication: pub}); err == nil || !strings.Contains(err.Error(), "Канал заблоковано") || calls != 0 {
		t.Fatal("a banned channel holds its queue", err, calls)
	}
	var status string
	if err = s.Store.Reader().QueryRow(`SELECT status FROM publications WHERE id=?`, pub).Scan(&status); err != nil || status != "SCHEDULED" {
		t.Fatal("a held job stays scheduled", status, err)
	}

	// Lift the ban by hand and give the video another language: the job goes to review instead.
	if _, err = s.Store.Writer().Exec(`UPDATE platform_accounts SET account_status='ACTIVE', banned_at=NULL, banned_reason='' WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	if err = s.Store.SetSession(ctx, id, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Store.Writer().Exec(`UPDATE variants SET language='de-DE' WHERE id=(SELECT variant_id FROM publications WHERE id=?)`, pub); err != nil {
		t.Fatal(err)
	}
	r, err = s.Run(ctx, Options{})
	if err != nil || r.Blocked != 1 || calls != 0 {
		t.Fatal("a foreign-language video must not reach the executor", r, err, calls)
	}
	if err = s.Store.Reader().QueryRow(`SELECT status FROM publications WHERE id=?`, pub).Scan(&status); err != nil || status != "ACTION_REQUIRED" ||
		guardEvents(t, s, "guard_reject") != 1 {
		t.Fatal("the rejected job waits for review", status, err)
	}
}

// Control: with an active proxy and a live channel the guard lets the job through.
func TestGuardAllowsHealthyChannel(t *testing.T) {
	ctx := context.Background()
	s, id, _ := fixture(t, "youtube")
	if err := s.Store.ConfigurePublisher(ctx, id, db.PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_TEST_1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Store.SetSession(ctx, id, "ACTIVE", ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PROXY_TEST_1", "http://127.0.0.1:18080")
	calls := 0
	s.execute = func(ctx context.Context, _ string, q request) (outcome, error) {
		calls++
		return outcome{state: "PUBLISHED", link: "https://www.youtube.com/shorts/dQw4w9WgXcQ"}, q.commit(ctx)
	}
	r, err := s.Run(ctx, Options{})
	if err != nil || r.Published != 1 || calls != 1 || guardEvents(t, s, "guard_hold")+guardEvents(t, s, "guard_reject") != 0 {
		t.Fatal(r, err, calls)
	}
}
