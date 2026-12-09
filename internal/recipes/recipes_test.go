package recipes

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRepoCatalogAndMatch(t *testing.T) {
	cat, err := LoadDir(filepath.Join("..", "..", "config", "recipes"))
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}

	r, err := cat.MatchSourceType("long_talking")
	if err != nil {
		t.Fatalf("MatchSourceType(long_talking) failed: %v", err)
	}
	if r.RecipeID != "long_talking_basic" || !r.UsesSourceVideo || r.MaxBrandsPerClip != 1 {
		t.Fatalf("unexpected recipe: %+v", r)
	}

	for _, unsupported := range []string{"short_dirty_vertical", "short_clean_vertical", "no_speech_visual", ""} {
		if _, mErr := cat.MatchSourceType(unsupported); !errors.Is(mErr, ErrUnsupportedSource) {
			t.Errorf("MatchSourceType(%q) err=%v, want ErrUnsupportedSource", unsupported, mErr)
		}
	}
}

func TestLoadDirRejectsUnknownFieldsAndBadStage(t *testing.T) {
	dir := t.TempDir()
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte(`{"recipe_id":"bad","source_type":"x","unknown":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(dir); err == nil {
		t.Fatalf("expected error for unknown JSON field")
	}
}

func TestPlanFanoutAndReFanout(t *testing.T) {
	r := Recipe{
		RecipeID:         "long_talking_basic",
		SourceType:       "long_talking",
		UsesSourceVideo:  true,
		MaxBrandsPerClip: 1,
	}

	clips := []ClipSlot{{ClipID: "clip_1"}, {ClipID: "clip_2"}}
	brands2 := []string{"brand_a", "brand_b", "brand_a"}

	// Initial fanout across 2 brands allocates 2 distinct clips.
	p1 := PlanFanout(r, clips, nil, brands2)
	if len(p1.Assignments) != 2 || p1.AdditionalClipsNeeded != 0 {
		t.Fatalf("initial plan=%+v, want 2 assignments and 0 extra clips", p1)
	}
	if p1.Assignments[0] != (VariantPair{ClipID: "clip_1", BrandID: "brand_a"}) ||
		p1.Assignments[1] != (VariantPair{ClipID: "clip_2", BrandID: "brand_b"}) {
		t.Fatalf("unexpected initial assignments: %+v", p1.Assignments)
	}

	// Idempotent re-run with same brands produces 0 new work.
	pSame := PlanFanout(r, clips, p1.Assignments, brands2)
	if len(pSame.Assignments) != 0 || pSame.AdditionalClipsNeeded != 0 {
		t.Fatalf("expected idempotent empty plan, got %+v", pSame)
	}

	// Re-fanout when a 3rd brand appears and only 2 clips exist requests 1 more clip.
	brands3 := []string{"brand_a", "brand_b", "brand_c"}
	pNeedClip := PlanFanout(r, clips, p1.Assignments, brands3)
	if len(pNeedClip.Assignments) != 0 || pNeedClip.AdditionalClipsNeeded != 1 {
		t.Fatalf("expected 1 additional clip needed, got %+v", pNeedClip)
	}

	// Once clip_3 is available, re-fanout assigns brand_c to clip_3 without touching existing brands.
	clips3 := append(clips, ClipSlot{ClipID: "clip_3"})
	pReady := PlanFanout(r, clips3, p1.Assignments, brands3)
	if len(pReady.Assignments) != 1 || pReady.AdditionalClipsNeeded != 0 {
		t.Fatalf("expected 1 new assignment, got %+v", pReady)
	}
	if pReady.Assignments[0] != (VariantPair{ClipID: "clip_3", BrandID: "brand_c"}) {
		t.Fatalf("unexpected assignment for brand_c: %+v", pReady.Assignments[0])
	}

	// Non-source-video recipe shares 1 clip across all active brands.
	remix := Recipe{RecipeID: "script_remix", SourceType: "short_dirty_vertical", UsesSourceVideo: false, MaxBrandsPerClip: 1}
	pRemix := PlanFanout(remix, []ClipSlot{{ClipID: "clip_short"}}, nil, brands3)
	if len(pRemix.Assignments) != 3 || pRemix.AdditionalClipsNeeded != 0 {
		t.Fatalf("unexpected remix fanout: %+v", pRemix)
	}
}
