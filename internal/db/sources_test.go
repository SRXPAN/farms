package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/models"
)

func TestParseSourceURLAndSafeIDs(t *testing.T) {
	cases := []struct {
		url      string
		platform string
		extID    string
	}{
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=12s", "youtube", "dQw4w9WgXcQ"},
		{"https://youtu.be/AbC_123-xyz?si=test", "youtube", "AbC_123-xyz"},
		{"https://www.youtube.com/shorts/ShortVid99", "youtube", "ShortVid99"},
		{"https://www.tiktok.com/@creator/video/7345678901234567890", "tiktok", "7345678901234567890"},
		{"https://www.instagram.com/reel/CxYz123Ab/", "instagram", "CxYz123Ab"},
		{"https://x.com/user/status/1899999999999", "x", "1899999999999"},
	}
	for _, tc := range cases {
		plat, extID, srcID, err := ParseSourceURL(tc.url)
		if err != nil {
			t.Fatalf("ParseSourceURL(%q) error: %v", tc.url, err)
		}
		if plat != tc.platform || extID != tc.extID {
			t.Errorf("ParseSourceURL(%q) = (%q, %q), want (%q, %q)", tc.url, plat, extID, tc.platform, tc.extID)
		}
		if !models.IsValidSafeID(srcID) {
			t.Errorf("unsafe source_id %q for %q", srcID, tc.url)
		}
	}

	// Case-sensitive YouTube IDs must map to distinct safe source_ids.
	_, _, id1, _ := ParseSourceURL("https://youtu.be/AbCdEfGhIjK")
	_, _, id2, _ := ParseSourceURL("https://youtu.be/abcdefghijk")
	if id1 == id2 {
		t.Fatalf("expected distinct hashed source_id for case-variant IDs: %s", id1)
	}

	if _, _, _, err := ParseSourceURL("ftp://bad.host/file.mp4"); err == nil {
		t.Fatalf("expected error for non-http URL")
	}
}

func TestAddOrGetSourceTriageAndList(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(filepath.Join(dir, "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Close() }()

	ctx := context.Background()
	if err := store.MigrateDir(ctx, filepath.Join("..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	src, existed, err := store.AddOrGetSource(ctx, "https://www.youtube.com/watch?v=dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatalf("AddOrGetSource create failed: %v", err)
	}
	if existed || src.Status != "PENDING" || src.OriginPlatform != "youtube" || src.ExternalID != "dQw4w9WgXcQ" {
		t.Fatalf("unexpected created source: existed=%v src=%+v", existed, src)
	}

	// Submitting the same video via youtu.be must return the existing row (Re-fanout).
	dup, existed2, err := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("AddOrGetSource duplicate failed: %v", err)
	}
	if !existed2 || dup.ID != src.ID {
		t.Fatalf("expected existing source %s on duplicate URL, got existed=%v dup=%+v", src.ID, existed2, dup)
	}

	// Claim DOWNLOADING -> UpdateSourceTriage -> TRIAGED.
	ok, err := store.ClaimJob(ctx, TableSources, src.ID, "PENDING", "DOWNLOADING", "boot-1", now)
	if err != nil || !ok {
		t.Fatalf("ClaimJob failed: ok=%v err=%v", ok, err)
	}
	if err := store.UpdateSourceTriage(
		ctx, src.ID, "Podcast Episode 1", 600.0, 1920, 1080,
		"long_talking", `{"orientation":"16:9"}`, "temp/src/audio.webm", "", now.Add(2*time.Minute),
	); err != nil {
		t.Fatalf("UpdateSourceTriage failed: %v", err)
	}

	list, err := store.ListSources(ctx)
	if err != nil {
		t.Fatalf("ListSources failed: %v", err)
	}
	if len(list) != 1 || list[0].Status != "TRIAGED" || list[0].Title != "Podcast Episode 1" {
		t.Fatalf("unexpected ListSources output: %+v", list)
	}
	if list[0].SourceType == nil || *list[0].SourceType != "long_talking" {
		t.Fatalf("expected source_type=long_talking, got %+v", list[0].SourceType)
	}
}
