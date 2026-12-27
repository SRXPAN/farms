package pipeline

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"farms/internal/db"
	"farms/internal/qc"
)

func TestSpareShotFollowsTagsThenLength(t *testing.T) {
	pool := []db.TopicShot{
		{ID: "used", VisualTags: []string{"car"}, DurationMs: 3000},
		{ID: "beach", VisualTags: []string{"beach"}, DurationMs: 3000},
		{ID: "short", VisualTags: []string{"police cars"}, DurationMs: 900},
		{ID: "long", VisualTags: []string{"police car"}, DurationMs: 3000},
		{ID: "banned", VisualTags: []string{"police car chase"}, DurationMs: 9000},
	}
	s := newSpareShots(pool, []string{"used"}, map[string]bool{"banned": true})
	sc := storyScene{Narration: "The police chase never ends"}
	for _, want := range []string{"long", "short", "beach"} {
		if sh, ok := s.take(sc, nil, 2500); !ok || sh.ID != want {
			t.Fatal(sh.ID, want)
		}
	}
	if _, ok := s.take(sc, nil, 2500); ok {
		t.Fatal("empty reserve")
	}
	// Without any signal the least-used order decides.
	s = newSpareShots(pool[:2], nil, nil)
	if sh, _ := s.take(storyScene{Narration: "nothing here"}, nil, 1000); sh.ID != "used" {
		t.Fatal(sh.ID)
	}
	// The intended shot's tags help when the narration is in another language.
	s = newSpareShots(pool[:4], nil, nil)
	if sh, _ := s.take(storyScene{Narration: "Погоня не вщухає"}, []string{"beach"}, 1000); sh.ID != "beach" {
		t.Fatal(sh.ID)
	}
}

func TestReplaceOnlyTheDefectiveShot(t *testing.T) {
	story := func() *topicStoryboard {
		return &topicStoryboard{ShotIDs: []string{"a", "b"}, Scenes: []storyScene{{Shot: 1}, {Shot: 2}}}
	}
	cuts := []renderCut{{Shot: "a", Start: 0, End: 2000}, {Shot: "b", Start: 2000, End: 4000}, {Shot: "fill", Start: 4000, End: 5000}}
	pool := []db.TopicShot{{ID: "a"}, {ID: "b"}, {ID: "fill"}, {ID: "c"}}
	sb := story()
	if bad := replaceShots(sb, pool, cuts, []float64{2.5}, nil); !slices.Equal(bad, []string{"b"}) || !slices.Equal(sb.ShotIDs, []string{"a", "c"}) {
		t.Fatal(bad, sb.ShotIDs)
	}
	sb = story()
	if bad := replaceShots(sb, pool, cuts, []float64{4.2}, nil); !slices.Equal(bad, []string{"fill"}) || !slices.Equal(sb.ShotIDs, []string{"a", "b"}) {
		t.Fatal(bad, sb.ShotIDs)
	}
	sb = story()
	if bad := replaceShots(sb, pool[:2], cuts, []float64{0}, nil); bad != nil || !swapOpening(sb) || sb.ShotIDs[0] != "b" {
		t.Fatal(bad, sb.ShotIDs)
	}
}

func TestLoudnessRepairTarget(t *testing.T) {
	lufs := -20.0
	rep := qc.Report{Thresholds: qc.Thresholds{MinLUFS: -16, MaxLUFS: -12}, Measure: &qc.Measure{LUFS: &lufs}}
	if got, ok := correctedLUFS(rep, -14); !ok || got != -10 { // +6 dB, limited by the renderer
		t.Fatal(got, ok)
	}
	if _, ok := correctedLUFS(rep, -10); ok {
		t.Fatal("no further correction is possible")
	}
	lufs = -14
	if _, ok := correctedLUFS(rep, -14); ok {
		t.Fatal("loudness is fine")
	}
	v := db.Variant{RenderManifest: `{"qc_rebuild":true,"qc_repairs":[{"target_lufs":-12,"rejected_shots":["x"]},{"revoice":true}]}`}
	if h := repairsOf(v); h.lufs(-14) != -12 || !h.rejected()["x"] || !h.revoice() || repairsOf(db.Variant{}).lufs(-14) != -14 {
		t.Fatal(h)
	}
}

func TestVoiceCheckpointNeedsIntactFiles(t *testing.T) {
	dir := t.TempDir()
	audio, words := filepath.Join(dir, "narration.wav"), filepath.Join(dir, "words.json")
	for _, p := range []string{audio, words} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	data := map[string]any{"audio_path": audio, "words_path": words}
	if err := saveVoice(dir, "key", 7, 0, data); err != nil {
		t.Fatal(err)
	}
	if got, rate, ok := loadVoice(dir, "key"); !ok || rate != 7 || strVal(got, "audio_path") != audio {
		t.Fatal(got, rate, ok)
	}
	if _, _, ok := loadVoice(dir, "other"); ok {
		t.Fatal("changed text or voice must be spoken again")
	}
	if err := os.WriteFile(audio, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := loadVoice(dir, "key"); ok {
		t.Fatal("damaged audio reused")
	}
	data["audio_path"] = filepath.Join(filepath.Dir(dir), "elsewhere.wav")
	if err := saveVoice(dir, "key", 0, 0, data); err == nil {
		t.Fatal("path outside the working folder accepted")
	}
}
