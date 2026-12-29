package db

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestPhase2PipelineAndOutboxLifecycle(t *testing.T) {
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
	b, err := store.CreateBrand(ctx, Brand{
		ID: "brand_uk", Slug: "uk", Name: "UK Tech", Niche: "tech",
		Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv",
		OfferURL: "https://example.com", CTAText: "Лінк у профілі",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, PlatformAccount{
		ID: "acc_uk_yt", BrandID: b.ID, Platform: "youtube", Handle: "@uktech",
		ExecutionMode: "manual_outbox", CTAMode: "bio_link",
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now)
	if err != nil {
		t.Fatal(err)
	}

	clip, existed, err := store.CreateOrGetClip(ctx, SourceClip{
		SourceID: src.ID, StartMs: 1000, EndMs: 31000, RecipeID: "long_talking_basic",
	}, now)
	if err != nil || existed {
		t.Fatalf("CreateOrGetClip failed: existed=%v err=%v", existed, err)
	}
	clipDup, existed2, err := store.CreateOrGetClip(ctx, SourceClip{
		SourceID: src.ID, StartMs: 1000, EndMs: 31000, RecipeID: "long_talking_basic",
	}, now)
	if err != nil || !existed2 || clipDup.ID != clip.ID {
		t.Fatalf("expected idempotent clip reuse, got existed=%v err=%v", existed2, err)
	}

	if ok, err := store.ClaimJob(ctx, TableSourceClips, clip.ID, "PENDING", "CUTTING", "b1", now); err != nil || !ok {
		t.Fatalf("claim clip failed: ok=%v err=%v", ok, err)
	}
	if err := store.UpdateClipReady(ctx, clip.ID, "temp/clip.mp4", "data/cache/t.json", now); err != nil {
		t.Fatal(err)
	}

	v, vExisted, err := store.CreateOrGetVariant(ctx, Variant{
		ClipID: clip.ID, BrandID: b.ID, RecipeID: "long_talking_basic", Language: "uk-UA",
	}, now)
	if err != nil || vExisted {
		t.Fatalf("CreateOrGetVariant failed: existed=%v err=%v", vExisted, err)
	}
	_, _ = store.ClaimJob(ctx, TableVariants, v.ID, "PENDING", "MUTATING", "b1", now)
	if err := store.SaveVariantMutation(ctx, v.ID, "bold_statement", `{"caption_text":"Привіт!"}`, VideoCTA{}, now); err != nil {
		t.Fatal(err)
	}
	_, _ = store.ClaimJob(ctx, TableVariants, v.ID, "MUTATED", "RENDERING", "b1", now)
	if err := store.SaveVariantRender(ctx, v.ID, "temp/v.mp4", "temp/c.jpg", 30.0, now); err != nil {
		t.Fatal(err)
	}
	_, _ = store.ClaimJob(ctx, TableVariants, v.ID, "RENDERED", "VALIDATING", "b1", now)
	st, err := store.CompleteVariantQC(ctx, v.ID, QCPassed, false, "{}", 29.5, now)
	if err != nil || st != "REVIEW_BUFFER" {
		t.Fatalf("expected REVIEW_BUFFER, got %s err=%v", st, err)
	}
	if err := store.ApproveReviewed(ctx, v.ID, now, false, 0); err != nil {
		t.Fatal(err)
	}

	pub, pEx, err := store.CreateOrGetPublication(ctx, Publication{
		VariantID: v.ID, AccountID: acc.ID, Platform: "youtube", CaptionText: "Опис",
		ScheduledAt: FormatTime(now.Add(2 * time.Hour)),
	}, now)
	if err != nil || pEx {
		t.Fatalf("CreateOrGetPublication failed: pEx=%v err=%v", pEx, err)
	}
	counts, err := store.AccountScheduledCountsByLocalDate(ctx, acc.ID, b.TargetTimezone)
	if err != nil || counts["2026-12-09"] != 1 {
		t.Fatalf("unexpected local day counts: %+v err=%v", counts, err)
	}

	if err := store.MarkPublicationExported(ctx, pub, now); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListOutboxPublications(ctx, "EXPORTED")
	if err != nil || len(list) != 1 || list[0].BrandName != "UK Tech" {
		t.Fatalf("unexpected outbox list: %+v err=%v", list, err)
	}
	if err := store.ConfirmPublication(ctx, pub.ID, "https://youtube.com/shorts/abc12345678", now); err != nil {
		t.Fatal(err)
	}
}
