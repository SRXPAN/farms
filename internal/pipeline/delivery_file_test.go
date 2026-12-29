package pipeline

import (
	"context"
	"errors"
	"os"
	"testing"

	"farms/internal/db"
	"farms/internal/staging"
)

// A video without a genre has no decision, but its technical check is about one exact file as well.
func TestAnotherFileIsNotDeliveredAfterTheCheck(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	f.ownerAllows(t)
	farmExec(t, f.Store, "DELETE FROM variant_research")
	farmExec(t, f.Store, "DELETE FROM variant_editorial")
	farmExec(t, f.Store, "DELETE FROM video_decisions")
	farmExec(t, f.Store, "UPDATE variants SET script_json=json_set(json_remove(script_json,'$.genre'),'$.hook_text','Hook')")
	v, _ := f.board(t, id)
	if err := f.recheck(ctx, "boot", v.Variant); err != nil {
		t.Fatal(err)
	}
	if v, _ = f.board(t, id); v.Status != "READY" {
		t.Fatal("the brand has not approved it:", v.Status, v.QCReport)
	}
	send := db.Delivery{VariantID: id, VideoPath: *v.VideoPath, Platform: "youtube"}
	if err := f.Store.CheckDelivery(ctx, send, f.now()); err != nil {
		t.Fatal("the checked file does not go out:", err)
	}
	if err := os.WriteFile(send.VideoPath, []byte("another film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CheckDelivery(ctx, send, f.now()); !errors.Is(err, db.ErrNotApproved) {
		t.Fatal("a file that nobody has checked goes out:", err)
	}
	if err := os.Remove(send.VideoPath); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CheckDelivery(ctx, send, f.now()); err == nil {
		t.Fatal("a file that is gone may go out")
	}
	// A check made before the fingerprint was kept says nothing about the file, and its video is not stopped.
	farmExec(t, f.Store, "UPDATE variants SET qc_report=json_remove(qc_report,'$.video_sha256')")
	if err := f.Store.CheckDelivery(ctx, send, f.now()); err != nil {
		t.Fatal(err)
	}
}
