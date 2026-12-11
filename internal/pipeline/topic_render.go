package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/sanity"
)

const (
	topicMaxVideoSec = 60.0 // validator cap
	topicMinVideoSec = 15.0
	topicCTATailSec  = 1.0
	minSegmentMs     = 400
)

type ttsWord struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Word    string `json:"word"`
}

type span struct{ StartMs, EndMs int64 }

type segment struct {
	ShotID     string
	ShotPath   string
	DurationMs int64
}

// renderTopicVariant voices a MUTATED topic storyboard with the configured TTS provider, cuts scenes on spoken word
// boundaries and renders the multi_scene montage. Failures follow the normal variant state machine.
func (e *Engine) renderTopicVariant(ctx context.Context, bootID string, v db.Variant, sum *RunSummary) {
	claimed, err := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "MUTATED", "RENDERING", bootID, e.now())
	if err != nil || !claimed {
		return
	}
	fail := func(code models.CoreErrorCode, reason string) {
		_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "RENDERING", code, reason, e.now())
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || len(sb.Scenes) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
		fail(models.CoreErrInvalidMedia, "сторіборд теми пошкоджений (scenes/shot_ids)")
		return
	}
	workdir := filepath.Join(e.Root, "temp", db.TopicSourceID(sb.TopicID), v.ID)

	narration := make([]string, len(sb.Scenes))
	for i, sc := range sb.Scenes {
		narration[i] = strings.TrimSpace(sc.Narration)
	}
	ttsDir := filepath.Join(e.Root, "adapters", "mutator", "tts")
	ttsManifest, err := runner.LoadManifest(filepath.Join(ttsDir, "adapter.json"))
	if err != nil {
		fail(models.CoreErrTransient, err.Error())
		return
	}
	bID := v.BrandID
	tts, err := e.Runner.Execute(ctx, runner.Call{Manifest: ttsManifest, AdapterDir: ttsDir, Request: models.AdapterRequest{
		JobID: db.TopicSourceID(sb.TopicID), Stage: models.StageMutator, SchemaVersion: "1.1", Workdir: workdir, BrandID: &bID,
		Payload: map[string]any{"text": strings.Join(narration, " "), "language": v.Language, "voice": v.VoiceID,
			"provider": e.Config.TTSProvider, "scenes": narration, "local_models_dir": filepath.Join(e.Root, "tools", "models", "piper")},
	}})
	if err != nil {
		fail(coreOr(tts.CoreErr), "TTS: "+tts.ErrorReason)
		return
	}
	if strVal(tts.Result.Data, "engine") == "piper" && e.Config.TTSProvider != "local" {
		if e.alert != nil {
			e.alert(ctx, "tts", "TTS fallback: Edge → Piper CPU")
		}
		e.warn(sum, "Edge TTS недоступний, озвучено локально через Piper", "variant_id", v.ID)
	}
	audioPath, wordsPath := strVal(tts.Result.Data, "audio_path"), strVal(tts.Result.Data, "words_path")
	durMs := int64(floatVal(tts.Result.Data, "duration_ms"))
	durSec := float64(durMs) / 1000
	if cErr := sanity.CheckTTSDuration(durSec, topicMaxVideoSec, topicCTATailSec); cErr != nil || durSec < topicMinVideoSec {
		fail(models.CoreErrContentRejected, fmt.Sprintf("озвучка %.1f с поза межами %.0f..%.0f с", durSec, topicMinVideoSec, topicMaxVideoSec-topicCTATailSec))
		return
	}
	var words []ttsWord
	raw, rErr := os.ReadFile(wordsPath)
	if rErr != nil || json.Unmarshal(raw, &words) != nil || len(words) == 0 {
		fail(models.CoreErrTransient, "TTS: invalid words.json")
		return
	}
	counts := make([]int, len(narration))
	if values, ok := tts.Result.Data["scene_word_counts"].([]any); ok {
		if len(values) != len(counts) {
			fail(models.CoreErrTransient, "TTS: invalid scene count")
			return
		}
		total := 0
		for i, val := range values {
			n, ok := val.(float64)
			if !ok || n < 1 || n != float64(int(n)) {
				fail(models.CoreErrTransient, "TTS: invalid scene word count")
				return
			}
			counts[i] = int(n)
			total += counts[i]
		}
		if total != len(words) {
			fail(models.CoreErrTransient, "TTS: inconsistent scene boundaries")
			return
		}
	} else {
		for i, n := range narration {
			counts[i] = len(spokenWords(n))
		}
	}
	segments, used, sErr := e.topicSegments(ctx, sb, sceneSpans(counts, words, durMs))
	if sErr != nil {
		fail(models.CoreErrInvalidMedia, sErr.Error())
		return
	}

	scenes := make([]map[string]any, len(segments))
	for i, s := range segments {
		scenes[i] = map[string]any{"shot_path": s.ShotPath, "duration_ms": s.DurationMs}
	}
	renderDir := filepath.Join(e.Root, "adapters", "renderer", "ffmpeg_stable_ts")
	renderManifest, err := runner.LoadManifest(filepath.Join(renderDir, "adapter.json"))
	if err != nil {
		fail(models.CoreErrTransient, err.Error())
		return
	}
	out, err := e.Runner.Execute(ctx, runner.Call{Manifest: renderManifest, AdapterDir: renderDir,
		Locks: []orchestrator.LockKey{orchestrator.CPURenderLock()},
		Request: models.AdapterRequest{JobID: db.TopicSourceID(sb.TopicID), Stage: models.StageRenderer, SchemaVersion: "1.1",
			Workdir: workdir, BrandID: &bID, Payload: map[string]any{
				"mode": "multi_scene", "scenes": scenes, "audio_path": audioPath, "words_path": wordsPath,
				"hook_text": sb.HookText, "project_root": e.Root, "ffmpeg_encoder": e.Config.FFMPEGEncoder,
				"detected_encoder": e.Hardware.VideoEncoder,
			}}})
	if err != nil {
		fail(coreOr(out.CoreErr), out.ErrorReason)
		return
	}
	rendered := floatVal(out.Result.Data, "duration_sec")
	if rendered <= 0 {
		rendered = durSec
	}
	if sErr := e.Store.SaveVariantRender(ctx, v.ID, strVal(out.Result.Data, "video_path"),
		strVal(out.Result.Data, "cover_path"), rendered, e.now()); sErr != nil {
		e.warn(sum, "не вдалося зберегти рендер теми", "variant_id", v.ID, "err", sErr)
		return
	}
	_ = e.Store.TouchTopicShots(ctx, used, e.now())
	sum.VariantsRendered++
}

// topicSegments turns scene spans into shot segments. A scene longer than its shot is continued
// with further clean shots not used elsewhere in this video (instead of a long visible loop).
func (e *Engine) topicSegments(ctx context.Context, sb topicStoryboard, spans []span) ([]segment, []string, error) {
	pool, err := e.Store.ListCleanTopicShots(ctx, sb.TopicID)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]db.TopicShot, len(pool))
	for _, sh := range pool {
		byID[sh.ID] = sh
	}
	inVideo := map[string]bool{}
	for _, id := range sb.ShotIDs {
		inVideo[id] = true
	}
	spare := make([]db.TopicShot, 0, len(pool))
	for _, sh := range pool {
		if !inVideo[sh.ID] {
			spare = append(spare, sh)
		}
	}
	var segs []segment
	var used []string
	take := func(sh db.TopicShot, ms int64) {
		segs = append(segs, segment{ShotID: sh.ID, ShotPath: sh.FilePath, DurationMs: ms})
		used = append(used, sh.ID)
	}
	for i, sp := range spans {
		sh, ok := byID[sb.ShotIDs[i]]
		if !ok { // shot deleted or marked bad after the storyboard was written
			if len(spare) == 0 {
				return nil, nil, fmt.Errorf("шот сцени %d більше недоступний, а запасних чистих шотів немає", i+1)
			}
			sh, spare = spare[0], spare[1:]
		}
		remaining := sp.EndMs - sp.StartMs
		for remaining > 0 {
			chunk := min(remaining, max(sh.DurationMs, minSegmentMs))
			if remaining-chunk < minSegmentMs || len(spare) == 0 {
				chunk = remaining // short tail or no spare shots: let the renderer loop this shot
			}
			take(sh, chunk)
			remaining -= chunk
			if remaining > 0 {
				sh, spare = spare[0], spare[1:]
			}
		}
	}
	return segs, used, nil
}

// sceneSpans maps scenes onto the narration timeline with TTS word timestamps: scene i starts at the
// first word of its narration (scene 0 at 0) and ends where the next begins (last at audio end), so
// every cut lands on a spoken word boundary. Spans are kept monotonic with >= minSegmentMs each.
func sceneSpans(wordCounts []int, words []ttsWord, totalMs int64) []span {
	n := len(wordCounts)
	starts := make([]int64, n)
	idx := 0
	for i, wc := range wordCounts {
		switch {
		case i == 0:
			starts[i] = 0
		case len(words) > 0:
			starts[i] = words[min(idx, len(words)-1)].StartMs
		default:
			starts[i] = totalMs * int64(i) / int64(n)
		}
		idx += wc
	}
	for i := 1; i < n; i++ {
		lo := starts[i-1] + minSegmentMs
		hi := totalMs - int64(n-i)*minSegmentMs
		starts[i] = max(lo, min(starts[i], hi))
	}
	spans := make([]span, n)
	for i := range spans {
		end := totalMs
		if i+1 < n {
			end = starts[i+1]
		}
		spans[i] = span{StartMs: starts[i], EndMs: end}
	}
	return spans
}

// spokenWords counts tokens that contain a letter or digit (edge-tts WordBoundary granularity).
func spokenWords(s string) []string {
	var out []string
	for _, tok := range strings.Fields(s) {
		if strings.IndexFunc(tok, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			out = append(out, tok)
		}
	}
	return out
}

func coreOr(code models.CoreErrorCode) models.CoreErrorCode {
	if code == "" {
		return models.CoreErrTransient
	}
	return code
}
