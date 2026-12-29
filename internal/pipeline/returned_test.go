package pipeline

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/staging"
)

// The brand approves by itself. A version that a person has returned still waits for a person, through every check.
func TestReturnedVersionWaitsForAPerson(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	f.ownerAllows(t)
	farmExec(t, f.Store, "DELETE FROM variant_research")
	farmExec(t, f.Store, "DELETE FROM variant_editorial")
	farmExec(t, f.Store, "UPDATE variants SET script_json=json_set(json_remove(script_json,'$.genre'),'$.hook_text','Hook')")
	row, err := f.Store.RevisionRow(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SwitchRevision(ctx, id, row, row, time.Now(), func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	for _, boot := range []string{"first", "second"} {
		v, _ := f.board(t, id)
		if err := f.recheck(ctx, boot, v.Variant); err != nil {
			t.Fatal(err)
		}
		if v, _ = f.board(t, id); v.Status == "READY" || v.QCStatus == "PENDING" {
			t.Fatalf("%s check: %s %s %s", boot, v.Status, v.QCStatus, v.QCReport)
		}
	}
	// The same film without the mark is approved by the brand: the mark is what holds it.
	farmExec(t, f.Store, "UPDATE variants SET qc_report='{}'")
	v, _ := f.board(t, id)
	if err := f.recheck(ctx, "third", v.Variant); err != nil {
		t.Fatal(err)
	}
	if v, _ = f.board(t, id); v.Status != "READY" {
		t.Fatal("the brand does not approve by itself, so this test proves nothing:", v.Status, v.QCReport)
	}
}

func farmExec(t *testing.T, s *db.Store, q string, args ...any) {
	t.Helper()
	if _, err := s.Writer().Exec(q, args...); err != nil {
		t.Fatal(q, err)
	}
}

// One brand with two channels of one platform: a restore keeps what went out on the second one, and a post that only
// waits there is not held.
func TestRestoreKnowsTwoChannelsOfOnePlatform(t *testing.T) {
	ctx, future := context.Background(), "2030-01-01T10:00:00.000Z"
	for _, waits := range []bool{false, true} {
		root := t.TempDir()
		store := openRegressStore(t, root)
		seedBrand(t, store, "brand_a", "uk-UA")
		if _, err := store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_two", BrandID: "brand_a", Platform: "youtube", Handle: "@two", ExecutionMode: "manual_outbox", CTAMode: "bio_link", MaxPostsPerDay: 10}, regressNow); err != nil {
			t.Fatal(err)
		}
		seedReadyVariant(t, store, "https://www.youtube.com/watch?v=goodgood001", "brand_a", writeVideo(t, filepath.Join(root, "temp", "x", "video.mp4")), regressNow)
		eng := &Engine{Root: root, Store: store, Now: func() time.Time { return regressNow }, Config: config.Config{}}
		pass := func() {
			t.Helper()
			var sum RunSummary
			if err := eng.scheduleAndExportReady(ctx, &sum); err != nil {
				t.Fatal(err)
			}
		}
		second := func() (status string) {
			t.Helper()
			if err := store.Reader().QueryRow("SELECT coalesce(max(status),'none') FROM publications WHERE account_id='acc_two'").Scan(&status); err != nil {
				t.Fatal(err)
			}
			return status
		}
		sent := "UPDATE publications SET status='PUBLISHED',commit_point_reached=1,post_url='https://youtube.com/shorts/'||account_id"
		farmExec(t, store, "UPDATE platform_accounts SET account_status=iif(id='acc_two' AND ?,'NEEDS_HUMAN','ACTIVE'),warmup_started_at=NULL", !waits)
		pass()
		want, path := "PUBLISHED", filepath.Join(t.TempDir(), "copy.db")
		if waits {
			want = "SCHEDULED"
			farmExec(t, store, "UPDATE publications SET scheduled_at=?,status='SCHEDULED' WHERE account_id='acc_two'", future)
			farmExec(t, store, sent+" WHERE account_id<>'acc_two'")
			farmExec(t, store, "VACUUM INTO ?", path)
		} else {
			farmExec(t, store, sent)
			farmExec(t, store, "UPDATE platform_accounts SET account_status='ACTIVE'")
			farmExec(t, store, "VACUUM INTO ?", path)
			pass()
			farmExec(t, store, sent)
		}
		if got := second(); got != want {
			t.Fatal("the test is not set up:", got)
		}
		held, err := store.RestoreFromSnapshot(ctx, path)
		if err != nil || held.Posts != 0 {
			t.Fatalf("waits=%v: %+v %v", waits, held, err)
		}
		if got := second(); got != want {
			t.Errorf("waits=%v: the second channel has %s after the restore", waits, got)
		}
	}
}
