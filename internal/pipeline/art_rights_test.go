package pipeline

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"farms/internal/artpack/testkit"
	"farms/internal/rights"
	"farms/internal/staging"
)

// The clothes and gestures of a finished video belong to an edition whose rights the owner may take back at any time.
// The next check names the first scene with the character and nothing is ready until a person replaces it.
func TestRevokedHostStopsTheFinishedVideo(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	pack, _ := testkit.Bolt(t, root)
	brand := f.topic.BrandID
	if err = f.Store.ImportArt(ctx, brand, pack, map[string]int{}); err != nil {
		t.Fatal(err)
	}
	if err = f.Store.DecideArt(ctx, brand, pack.Key(), 1, rights.Grant{Kind: "own", Proof: "Fixture 07"}, f.Now()); err != nil {
		t.Fatal(err)
	}
	edition, err := f.Store.ArtEdition(ctx, brand, pack.Key())
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Store.PinArt(ctx, brand, id, edition); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Store.Writer().Exec(`UPDATE variants SET render_manifest=json_set(render_manifest,'$.stage[0].art',json(?)) WHERE id=?`, `[{"key":"`+pack.Key()+`"}]`, id); err != nil {
		t.Fatal(err)
	}
	f.again(t, id)
	if v, _, r := f.decided(t, id); v.Status != "READY" || len(codes(r, "block")) != 0 {
		t.Fatal("an approved edition is refused", v.Status, r.Findings)
	}
	if err = f.Store.DecideArt(ctx, brand, pack.Key(), 2, rights.Grant{Kind: rights.Denied}, f.Now()); err != nil {
		t.Fatal(err)
	}
	f.again(t, id)
	if v, _, r := f.decided(t, id); v.Status == "READY" || !slices.Contains(codes(r, "block"), "host_rights") {
		t.Fatal("a revoked edition went through", v.Status, r.Findings)
	}
}
