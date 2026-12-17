package db

import (
	"context"
	"testing"
	"time"
)

func TestShotHashNormalizationAndHamming(t *testing.T) {
	if got := NormalizeHashHex("  0123ABCDEF456789 "); got != "0123abcdef456789" {
		t.Fatalf("NormalizeHashHex=%q", got)
	}
	for _, bad := range []string{"", "1234", "0123456789abcdeg", "0123456789abcdef0"} {
		if got := NormalizeHashHex(bad); got != "" {
			t.Fatalf("NormalizeHashHex(%q)=%q want empty", bad, got)
		}
	}
	dist, ok := HammingDistanceHex("0000000000000000", "000000000000003f") // 6 bits set
	if !ok || dist != 6 {
		t.Fatalf("HammingDistanceHex=(%d,%v) want (6,true)", dist, ok)
	}
	if _, ok := HammingDistanceHex("0000000000000000", "invalid"); ok {
		t.Fatal("expected invalid hash to return ok=false")
	}

	existing := []ShotHashPair{{ShotID: "shot_1", DHash: "0000000000000000", PHash: "ffffffffffffffff"}}
	if id, dup := IsPerceptualDuplicate("000000000000003f", "", existing, MaxShotHammingDistance); !dup || id != "shot_1" {
		t.Fatalf("expected dhash dist=6 match, got (%q,%v)", id, dup)
	}
	if id, dup := IsPerceptualDuplicate("000000000000007f", "", existing, MaxShotHammingDistance); dup {
		t.Fatalf("expected dhash dist=7 non-match, got (%q,%v)", id, dup)
	}
	if id, dup := IsPerceptualDuplicate("", "ffffffffffffffc0", existing, MaxShotHammingDistance); !dup || id != "shot_1" {
		t.Fatalf("expected phash dist=6 match, got (%q,%v)", id, dup)
	}
	if _, dup := IsPerceptualDuplicate("", "", existing, MaxShotHammingDistance); dup {
		t.Fatal("empty hashes must never match")
	}
}

func TestInsertTopicShotsCrossBrandAndIntraBatchDedup(t *testing.T) {
	store, b1 := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	b2, err := store.CreateBrand(ctx, Brand{Slug: "b2", Name: "B2", Niche: "games", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	t1, err := store.CreateTopic(ctx, b1.ID, "Topic One", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	t2, err := store.CreateTopic(ctx, b2.ID, "Topic Two", nil, now)
	if err != nil {
		t.Fatal(err)
	}

	// Batch 1 for brand 1: shot_a and an intra-batch duplicate shot_a_dup (Hamming dist = 2 on dhash), plus distinct shot_b.
	batch1 := []TopicShot{
		{FilePath: "a.mp4", ThumbPath: "a.jpg", DurationMs: 3000, DHash: "0000000000000000", PHash: "1111111111111111"},
		{FilePath: "a_dup.mp4", ThumbPath: "a_dup.jpg", DurationMs: 3000, DHash: "0000000000000003", PHash: "aaaaaaaaaaaaaaaa"},
		{FilePath: "b.mp4", ThumbPath: "b.jpg", DurationMs: 3000, DHash: "0f0f0f0f0f0f0f0f", PHash: "2222222222222222"},
	}
	ins1, err := store.InsertTopicShots(ctx, t1.ID, batch1, now)
	if err != nil || len(ins1) != 2 {
		t.Fatalf("batch1 inserted=%d err=%v (want 2)", len(ins1), err)
	}
	if ins1[0].FilePath != "a.mp4" || ins1[1].FilePath != "b.mp4" {
		t.Fatalf("unexpected accepted shots: %+v", ins1)
	}

	// Idempotent re-insert of a.mp4 with its own hashes must still succeed and return a.mp4.
	reins, err := store.InsertTopicShots(ctx, t1.ID, batch1[:1], now)
	if err != nil || len(reins) != 1 || reins[0].ID != ins1[0].ID {
		t.Fatalf("idempotent re-insert failed: %+v err=%v", reins, err)
	}

	// Batch 2 for brand 2: cross-brand phash duplicate (dist=6 from 1111111111111111 -> 111111111111112e has 6 bits diff) and unique shot_c.
	batch2 := []TopicShot{
		{FilePath: "cross_dup.mp4", ThumbPath: "c1.jpg", DurationMs: 3000, DHash: "f0f0f0f0f0f0f0f0", PHash: "111111111111112e"},
		{FilePath: "c.mp4", ThumbPath: "c2.jpg", DurationMs: 3000, DHash: "f0f0f0f0f0f0f0f0", PHash: "9999999999999999"},
	}
	ins2, err := store.InsertTopicShots(ctx, t2.ID, batch2, now)
	if err != nil || len(ins2) != 1 || ins2[0].FilePath != "c.mp4" {
		t.Fatalf("cross-brand dedup failed: %+v err=%v", ins2, err)
	}

	allHashes, err := store.ListAllShotHashes(ctx)
	if err != nil || len(allHashes) != 3 {
		t.Fatalf("ListAllShotHashes=%d err=%v (want 3)", len(allHashes), err)
	}
	got, err := store.GetTopicShot(ctx, ins1[0].ID)
	if err != nil || got.DHash != "0000000000000000" || got.PHash != "1111111111111111" {
		t.Fatalf("GetTopicShot=%+v err=%v", got, err)
	}
}

func TestBrandFeedAutoDraftAndMediaSettings(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()

	feed, err := store.AddBrandFeed(ctx, b.ID, "hackernews", "ai", "US", 60, now)
	if err != nil || !feed.AutoDraft {
		t.Fatalf("AddBrandFeed=%+v err=%v", feed, err)
	}
	if err := store.SetBrandFeedAutoDraft(ctx, feed.ID, false, now); err != nil {
		t.Fatal(err)
	}
	feeds, err := store.ListBrandFeeds(ctx)
	if err != nil || len(feeds) != 1 || feeds[0].AutoDraft {
		t.Fatalf("ListBrandFeeds=%+v err=%v", feeds, err)
	}

	ms, err := store.GetBrandMediaSettings(ctx, b.ID)
	if err != nil || !ms.VADTrim || !ms.Music || !ms.Memes || !ms.Overlays {
		t.Fatalf("default BrandMediaSettings=%+v err=%v", ms, err)
	}
	missing, err := store.GetBrandMediaSettings(ctx, "nonexistent")
	if err != nil || !missing.VADTrim || !missing.Music || !missing.Memes || !missing.Overlays {
		t.Fatalf("missing brand BrandMediaSettings=%+v err=%v", missing, err)
	}
}
