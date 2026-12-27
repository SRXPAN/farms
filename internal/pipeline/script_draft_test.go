package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/db"
)

const captionReply = `{"hook_text":"What happened when he opened the new map","caption_text":"The first reaction to the new city.","hashtags":["#gta6"]}`

// seedDonor is a clipped English video with n cut fragments. A later fragment has a stronger opening.
func seedDonor(t *testing.T, f *moneyFarm, n int) (db.Source, []db.SourceClip) {
	t.Helper()
	ctx := context.Background()
	src, _, err := f.Store.AddOrGetSource(ctx, "https://youtu.be/7eI5EtPjgqM", regressNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.Writer().Exec(`UPDATE sources SET status='CLIPPED',title='First look at the city',source_type='long_talking',triage_json='{"language":"en"}' WHERE id=?`, src.ID); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(f.Cache.RootDir, src.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	tx := `{"language":"en","segments":[{"start_ms":0,"end_ms":200000,"text":"he opens the map and the whole city is there"}]}`
	if err := os.WriteFile(filepath.Join(dir, "transcript.json"), []byte(tx), 0o644); err != nil {
		t.Fatal(err)
	}
	var clips []db.SourceClip
	for i := range n {
		score := float64(i)
		c, _, err := f.Store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: int64(i) * 40000, EndMs: int64(i)*40000 + 33600, RecipeID: "long_talking_basic", HookScore: &score}, regressNow)
		if err != nil {
			t.Fatal(err)
		}
		path := writeVideo(t, filepath.Join(f.Root, "temp", src.ID, fmt.Sprintf("%d.mp4", i)))
		if _, err := f.Store.Writer().Exec(`UPDATE source_clips SET status='READY',clip_path=?,transcript_path=? WHERE id=?`, path, filepath.Join(dir, "transcript.json"), c.ID); err != nil {
			t.Fatal(err)
		}
		clips = append(clips, c)
	}
	return src, clips
}

func TestDonorDraftWaitsForItsAuthor(t *testing.T) {
	ctx := context.Background()
	var seen []*ScriptJob
	var f *moneyFarm
	f = newMoneyFarm(t, func(string, int) string {
		seen = append(seen, ActiveScript(f.Store))
		return captionReply
	})
	src, clips := seedDonor(t, f, 2)
	brand, _ := f.Store.GetBrandByID(ctx, "brand_en")
	donors, err := ReadyDonors(ctx, f.Store, brand)
	if err != nil || len(donors) != 1 || donors[0].FreeClips != 2 || donors[0].Title != "First look at the city" {
		t.Fatalf("%+v %v", donors, err)
	}
	foreign := brand
	foreign.Language = "uk-UA"
	if other, err := ReadyDonors(ctx, f.Store, foreign); err != nil || len(other) != 0 {
		t.Fatalf("a brand of another language got the donor: %+v %v", other, err)
	}

	f.script = beginScript(f.Store, f.donorJob(ctx, src.ID, ScriptPrepare, "", brand.ID))
	id, err := f.draftDonor(ctx, src.ID, brand.ID)
	f.script.end()
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] == nil || seen[0].Stage != ScriptWriting || seen[0].SourceType != "donor" || seen[0].Title != "First look at the city" || seen[0].Progress != nil {
		t.Fatalf("job during the call: %+v", seen)
	}
	if ActiveScript(f.Store) != nil {
		t.Fatal("a finished job is still shown")
	}
	v, err := f.Store.GetVariantView(ctx, id)
	if err != nil || !IsDonorDraft(v) || v.ClipID != clips[1].ID || !strings.Contains(f.prompts[0], "the whole city is there") {
		t.Fatalf("%+v %v", v, err)
	}
	drafts, err := f.Store.ScriptDrafts(ctx)
	if err != nil || len(drafts) != 1 || drafts[0].VariantID != id {
		t.Fatalf("%+v %v", drafts, err)
	}
	// The automatic pass leaves the draft alone.
	var sum RunSummary
	if err := f.processMutatedVariants(ctx, "boot", &sum); err != nil || sum.VariantsRendered != 0 {
		t.Fatal(sum, err)
	}

	caption := "A calm caption about the city."
	if err := SaveHook(ctx, f.Store, f.Root, id, "stale", "Another hook for the map", nil, regressNow); !errors.Is(err, ErrScriptChanged) {
		t.Fatal(err)
	}
	if err := SaveHook(ctx, f.Store, f.Root, id, DraftRevision(v), "Another hook for the map", &caption, regressNow); err != nil {
		t.Fatal(err)
	}
	v, _ = f.Store.GetVariantView(ctx, id)
	if !strings.Contains(v.ScriptJSON, "Another hook for the map") || !strings.Contains(v.ScriptJSON, caption) || !IsDonorDraft(v) {
		t.Fatal(v.ScriptJSON)
	}

	if err := f.Store.ReleaseDonorDraft(ctx, v.Variant, regressNow); err != nil {
		t.Fatal(err)
	}
	if sum, err = f.renderOne(ctx, "boot", id); err != nil || sum.VariantsRendered != 1 {
		t.Fatal(sum, err)
	}
	if _, err := f.draftDonor(ctx, src.ID, brand.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.draftDonor(ctx, src.ID, brand.ID); !errors.Is(err, ErrNoFreeClip) {
		t.Fatal(err)
	}
}

func TestHeldOrderShowsItsProgress(t *testing.T) {
	ctx := context.Background()
	var pct []int
	var f *moneyFarm
	f = newMoneyFarm(t, func(_ string, call int) string {
		if job := ActiveScript(f.Store); job != nil && job.Progress != nil && job.Stage == ScriptWriting && job.Title == "GTA 6" {
			pct = append(pct, *job.Progress)
		}
		return storyReply(fmt.Sprintf("Angle %d", call), plainCaption, 7)
	})
	f.script = beginScript(f.Store, topicJob(f.topic))
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Count: 2, Hold: true})
	if err != nil || len(gen.Created) != 2 || fmt.Sprint(pct) != "[0 50]" || ActiveScript(f.Store) != nil {
		t.Fatalf("%+v %v %v", gen, pct, err)
	}
	// The card names the job that went the furthest, not the one that waits for the lock.
	first := beginScript(f.Store, ScriptJob{Stage: ScriptWriting, Title: "writes"})
	second := beginScript(f.Store, ScriptJob{Stage: ScriptPrepare, Title: "waits"})
	if job := ActiveScript(f.Store); job == nil || job.Title != "writes" || job.Label != "Написання сценарію" {
		t.Fatalf("%+v", job)
	}
	first.end()
	second.end()
}

func TestRewritePartKeepsTheScript(t *testing.T) {
	ctx := context.Background()
	f := newMoneyFarm(t, func(prompt string, call int) string {
		switch {
		case !strings.Contains(prompt, "Rewrite exactly one part"):
			return storyReply("Angle", plainCaption, 7)
		case call == 2: // far too long for a hook, sent back
			return `{"text":"` + strings.Repeat("city ", 40) + `"}`
		case strings.Contains(prompt, "narration of scene 2"):
			return `{"text":"` + strings.Replace(storyScene16, " ", " really ", 1) + `"}`
		}
		return `{"text":"This is what the new city hides from us"}`
	})
	gen, _, err := f.makeOrder(ctx, "boot", f.topic.ID, StoryOrder{Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	v, _ := f.Store.GetVariantView(ctx, gen.Created[0])
	text, err := f.rewritePart(ctx, v, RewriteOrder{Part: "hook", Current: "typed but not saved"})
	if err != nil || text != "This is what the new city hides from us" || len(f.prompts) != 3 || !strings.Contains(f.prompts[1], "typed but not saved") {
		t.Fatal(text, len(f.prompts), err)
	}
	if text, err = f.rewritePart(ctx, v, RewriteOrder{Part: "scene", Scene: 1}); err != nil || !strings.Contains(text, " really ") {
		t.Fatal(text, err)
	}
	if _, err := f.rewritePart(ctx, v, RewriteOrder{Part: "scene", Scene: 99}); err == nil {
		t.Fatal("a missing scene was rewritten")
	}
	if after, _ := f.Store.GetVariantView(ctx, v.ID); after.ScriptJSON != v.ScriptJSON {
		t.Fatal("a suggestion changed the script")
	}
	if err := SaveHook(ctx, f.Store, f.Root, v.ID, DraftRevision(v), text[:20]+" and the new city", nil, regressNow); err != nil {
		t.Fatal(err)
	}
	if n := SpokenSeconds(110, "short_40s"); n != 40 {
		t.Fatal(n)
	}
}
