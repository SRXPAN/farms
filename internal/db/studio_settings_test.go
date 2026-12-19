package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestStudioBrandDefaultsValidationAndStorage(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	got, err := store.GetStudioBrand(ctx, b.ID)
	if err != nil || got != DefaultStudioBrand() {
		t.Fatalf("an untouched brand must render as before: %+v %v", got, err)
	}
	want := DefaultStudioBrand()
	want.ShotMinMs, want.ShotMaxMs, want.HashDistance = 1500, 4500, 9
	want.MinSceneSec, want.FilterBlack, want.VisionFrames = 2.0, false, 2
	want.ScriptEngine, want.TonePreset, want.CustomInstruction, want.AngleStrictness = "local", "aggressive_hook", "Short punchy tone", "balanced"
	want.TTSEngine, want.VoiceID, want.VoiceRatePct = "kokoro", "am_michael", 7
	want.VADPauseMs, want.VADKeepPauseMs, want.VoiceLUFS = 420, 150, -13.5
	want.MusicVolumePct, want.Ducking, want.StockSearch = 14, false, false
	if err := store.SetStudioBrand(ctx, b.ID, want, now); err != nil {
		t.Fatal(err)
	}
	got, _ = store.GetStudioBrand(ctx, b.ID)
	got.UpdatedAt = ""
	if got != want {
		t.Fatalf("stored %+v, want %+v", got, want)
	}
	for name, mutate := range map[string]func(*StudioBrand){
		"short max":  func(s *StudioBrand) { s.ShotMaxMs = s.ShotMinMs },
		"hash":       func(s *StudioBrand) { s.HashDistance = 17 },
		"min_scene":  func(s *StudioBrand) { s.MinSceneSec = 0.2 },
		"vision":     func(s *StudioBrand) { s.VisionFrames = 4 },
		"tone":       func(s *StudioBrand) { s.TonePreset = "poem" },
		"strictness": func(s *StudioBrand) { s.AngleStrictness = "loose" },
		"engine":     func(s *StudioBrand) { s.TTSEngine = "xtts" },
		"script":     func(s *StudioBrand) { s.ScriptEngine = "gpt" },
		"rate":       func(s *StudioBrand) { s.VoiceRatePct = 30 },
		"pause":      func(s *StudioBrand) { s.VADPauseMs = 100 },
		"keep_pause": func(s *StudioBrand) { s.VADKeepPauseMs = 50 },
		"voice_lufs": func(s *StudioBrand) { s.VoiceLUFS = -24 },
		"music loud": func(s *StudioBrand) { s.MusicVolumePct = 80 },
	} {
		bad := want
		mutate(&bad)
		if err := store.SetStudioBrand(ctx, b.ID, bad, now); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
	if err := store.SetStudioBrand(ctx, "brand_missing", want, now); err == nil {
		t.Error("an unknown brand must be rejected")
	}
	media := BrandMediaSettings{VADTrim: false, Music: true, Memes: false, Overlays: true}
	if err := store.SetBrandMediaSettings(ctx, b.ID, media, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetBrandMediaSettings(ctx, b.ID); got != media {
		t.Fatalf("media toggles not stored: %+v", got)
	}
}

func TestPostingHoursAndWarmupDays(t *testing.T) {
	store, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	acc, err := store.CreateAccount(ctx, PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@hours"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if mask, err := store.GetPostingHours(ctx, acc.ID); err != nil || mask != "" {
		t.Fatalf("no grid means the window applies: %q %v", mask, err)
	}
	mask := strings.Repeat(strings.Repeat("0", 18)+"111"+strings.Repeat("0", 3), 7)
	if err := store.SetPostingHours(ctx, acc.ID, mask, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetPostingHours(ctx, acc.ID); got != mask {
		t.Fatalf("grid not stored: %q", got)
	}
	for _, bad := range []string{strings.Repeat("0", 168), strings.Repeat("1", 167), strings.Repeat("2", 168)} {
		if err := store.SetPostingHours(ctx, acc.ID, bad, now); err == nil {
			t.Errorf("mask %q… must be rejected", bad[:8])
		}
	}
	if err := store.SetPostingHours(ctx, acc.ID, "", now); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.GetPostingHours(ctx, acc.ID); got != "" {
		t.Fatalf("an empty grid returns the account to its window, got %q", got)
	}
	if err := store.SetWarmupDays(ctx, acc.ID, 10, now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetWarmupDays(ctx, acc.ID, 31, now); err == nil {
		t.Error("warmup above 30 days must be rejected")
	}
}
