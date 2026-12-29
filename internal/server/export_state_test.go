package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

// «Збережено на ПК» is said only about the bytes that were saved, and only while they are the present video.
func TestSavedFileIsComparedByItsBytes(t *testing.T) {
	s, store, root := newTestServer(t)
	work, saved := filepath.Join(root, "temp", "film.mp4"), filepath.Join(t.TempDir(), "Моє відео.mp4")
	id := seedVariantWithVideo(t, store, work)
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(work, "film one")
	put(saved, "film one")
	sum, err := fileSum(saved)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	v, err := store.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	record := func(sum string) {
		t.Helper()
		if err := store.SaveVariantExport(ctx, db.VariantExport{VariantID: id, BrandID: v.BrandID, SavedPath: saved, FolderPath: filepath.Dir(saved), MP4SHA256: sum}); err != nil {
			t.Fatal(err)
		}
	}
	record(sum)
	state := func() string {
		t.Helper()
		var out struct{ Exports []variantExportSummary }
		rec := do(t, s.Handler(), "GET", "/api/exports", nil, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &out); rec.Code != http.StatusOK || err != nil || len(out.Exports) != 1 {
			t.Fatal(rec.Code, rec.Body, err)
		}
		return out.Exports[0].State
	}
	want := func(state0 string) {
		t.Helper()
		if got := state(); got != state0 {
			t.Fatalf("%s, треба %s", got, state0)
		}
	}
	want("saved")
	put(saved, "film 2.0") // a file of the same size and name takes the place
	want("changed")
	put(saved, "film one")
	want("saved")
	put(work, "film two, longer")
	want("outdated")
	record("") // a record of an old version of the program has no fingerprint
	want("changed")
	record(sum)
	if err := os.Remove(work); err != nil {
		t.Fatal(err)
	}
	want("saved")
	if err := os.Remove(saved); err != nil {
		t.Fatal(err)
	}
	want("moved")

	put(saved, "not read yet")
	exportBudget = -time.Second
	defer func() { exportBudget = 1500 * time.Millisecond }()
	want("checking")
}
