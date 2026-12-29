package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"farms/internal/db"
	"farms/internal/drama"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/runner"
)

const (
	minSegmentMs  = 400
	maxRatePct    = 15  // a larger tempo change is audible
	voiceSpareSec = 2.5 // distance kept from a preset bound after the correction
	voiceNoiseSec = 1.0 // the least of it: two readings of one text differ by less
)

type ttsWord struct {
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Word    string `json:"word"`
}

type span struct{ StartMs, EndMs int64 }

// storyVoice is the finished narration with scene bounds on its timeline.
type storyVoice struct {
	audioPath, wordsPath string
	engine, model        string
	rate, pauseMs        int
	seconds              float64
	spans                []span
	cuts                 [][2]int64 // VAD splices on the narration timeline
	report               *voiceReport
	beats                []drama.Beat
}

// voiceStory synthesizes the narration and keeps its real length inside the preset: a script that
// misses it slightly is spoken once more at another tempo, anything further off is rejected.
// An empty error code means success.
func (e *Engine) voiceStory(ctx context.Context, v db.Variant, sb topicStoryboard, workdir string, p monetize.Preset, sum *RunSummary) (storyVoice, models.CoreErrorCode, string) {
	var out storyVoice
	e = e.voiceAtHome(v)
	if err := e.checkLanguage(v.Language, v.VoiceID, true); err != nil {
		return out, models.CoreErrContentRejected, err.Error()
	}
	dir := filepath.Join(e.Root, "adapters", "mutator", "tts")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return out, models.CoreErrTransient, err.Error()
	}
	narration, brandID := sb.narration(), v.BrandID
	vadTrim := true
	if e.Store != nil {
		if media, mErr := e.Store.GetBrandMediaSettings(ctx, brandID); mErr == nil {
			vadTrim = media.VADTrim
		}
	}
	studio := e.studioOf(ctx, brandID)
	out.pauseMs = studio.VADPauseMs
	plan := e.planVoice(db.Brand{ID: brandID, Language: v.Language, VoiceID: v.VoiceID}, sb, studio, e.speechOf(ctx, brandID), vadTrim)
	out.beats = plan.Beats
	key := voiceKey(plan.payload(studio.VoiceRatePct), p, manifest.SchemaVersion)
	data, rate, cached := loadVoice(workdir, key)
	if repairsOf(v).revoice() { // the recordings themselves are silent
		cached = false
		_ = os.RemoveAll(filepath.Join(workdir, "voice"))
	}
	if cached {
		out.engine, out.model, out.rate = strVal(data, "engine"), strVal(data, "voice"), rate
		out.seconds = floatVal(data, "duration_ms") / 1000
	}
	// The brand's tempo is the starting point. A correction for the preset is added on top of it.
	first := lastRate(workdir, studio.VoiceRatePct)
	tries := 1
	if first != studio.VoiceRatePct {
		tries = 2
	}
	for rate, try := first, 0; !cached; try++ {
		tts, err := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
			JobID: db.TopicSourceID(sb.TopicID), Stage: models.StageMutator, SchemaVersion: "1.1", Workdir: workdir, BrandID: &brandID,
			Payload: plan.payload(rate),
		}})
		if err != nil {
			return out, coreOr(tts.CoreErr), "TTS: " + tts.ErrorReason
		}
		data = tts.Result.Data
		out.engine, out.model, out.rate = strVal(data, "engine"), strVal(data, "voice"), rate
		out.seconds = floatVal(data, "duration_ms") / 1000
		if out.seconds >= p.MinVoiceSec && out.seconds <= p.MaxVoiceSec {
			break
		}
		fix := fitRate(out.seconds, p)
		if try >= tries || fix == 0 || max(rate+fix-studio.VoiceRatePct, studio.VoiceRatePct-rate-fix) > maxRatePct {
			return out, models.CoreErrContentRejected, fmt.Sprintf("озвучка триває %.1f с, а для цього формату потрібно від %.1f до %.1f с. Додайте або скоротіть текст", out.seconds, p.MinVoiceSec, p.MaxVoiceSec)
		}
		rate += fix
	}
	if !cached {
		e.reportVoiceFallback(ctx, v.ID, data, sum)
	}
	out.audioPath, out.wordsPath = strVal(data, "audio_path"), strVal(data, "words_path")
	out.cuts = vadCuts(data)
	var words []ttsWord
	raw, err := os.ReadFile(out.wordsPath)
	if err != nil || json.Unmarshal(raw, &words) != nil || len(words) == 0 {
		return out, models.CoreErrTransient, "TTS: invalid words.json"
	}
	counts, err := sceneWordCounts(data, narration, len(words))
	if err != nil {
		return out, models.CoreErrTransient, err.Error()
	}
	totalMs := int64(math.Round(out.seconds * 1000))
	out.spans = sceneSpans(counts, words, totalMs)
	report, err := plan.inspectVoice(data, words, totalMs)
	if err != nil {
		return out, models.CoreErrTransient, err.Error()
	}
	if cached {
		report.Spoken = 0
	}
	e.checkVoice(ctx, plan, &report, v.Language, workdir, out.audioPath, sum)
	out.report = &report
	if !cached {
		if err := saveVoice(workdir, key, out.rate, studio.VoiceRatePct, data); err != nil {
			e.warn(sum, "озвучку не збережено як чекпоінт", "variant_id", v.ID, "err", err)
		}
	}
	return out, "", ""
}

func (e *Engine) reportVoiceFallback(ctx context.Context, variant string, data map[string]any, sum *RunSummary) {
	var path []string
	if e.Config.TTSProvider != "local" {
		path = append(path, "Edge")
	}
	if data["kokoro_fallback"] == true {
		path = append(path, "Kokoro")
	}
	if len(path) == 0 {
		return
	}
	switch data["engine"] {
	case "kokoro":
		path = append(path, "Kokoro CPU")
	case "piper":
		path = append(path, "Piper CPU")
	default:
		return
	}
	msg := "TTS fallback: " + strings.Join(path, " → ")
	if e.alert != nil {
		e.alert(ctx, "tts", msg)
	}
	e.warn(sum, msg, "variant_id", variant)
}

// fitRate returns the tempo change in percent that moves a narration inside the preset, or 0 when
// the script itself has the wrong length. When the comfortable distance from the bound needs too much, the largest
// allowed change is enough as long as the voice still fits: a synthetic voice reads one text a little differently each time.
func fitRate(sec float64, p monetize.Preset) int {
	target := p.MinVoiceSec + voiceSpareSec
	if sec > p.MaxVoiceSec {
		target = p.MaxVoiceSec - voiceSpareSec
	}
	rate := int(math.Round((sec/target - 1) * 100))
	if rate >= -maxRatePct && rate <= maxRatePct {
		return rate
	}
	rate = min(maxRatePct, max(-maxRatePct, rate))
	if after := sec / (1 + float64(rate)/100); after < p.MinVoiceSec+voiceNoiseSec || after > p.MaxVoiceSec-voiceNoiseSec {
		return 0
	}
	return rate
}

// sceneWordCounts prefers the counts measured by the TTS adapter over counting words in the text.
func sceneWordCounts(data map[string]any, narration []string, words int) ([]int, error) {
	counts := make([]int, len(narration))
	values, ok := data["scene_word_counts"].([]any)
	if !ok {
		for i, n := range narration {
			counts[i] = len(spokenWords(n))
		}
		return counts, nil
	}
	if len(values) != len(counts) {
		return nil, fmt.Errorf("TTS: invalid scene count")
	}
	total := 0
	for i, val := range values {
		n, ok := val.(float64)
		if !ok || n < 1 || n != float64(int(n)) {
			return nil, fmt.Errorf("TTS: invalid scene word count")
		}
		counts[i] = int(n)
		total += counts[i]
	}
	if total != words {
		return nil, fmt.Errorf("TTS: inconsistent scene boundaries")
	}
	return counts, nil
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
