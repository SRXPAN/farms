package pipeline

import (
	"encoding/json"
	"math"

	"farms/internal/audioassets"
)

// Cuts use half-open output intervals. Frame boundaries are rounded cumulatively,
// never per shot, so rounding cannot accumulate across the narration.
type renderCut struct {
	Shot        string `json:"shot_id"`
	Scene       int    `json:"scene,omitempty"`
	Start       int64  `json:"start_ms"`
	End         int64  `json:"end_ms"`
	First       int64  `json:"first_frame"`
	Limit       int64  `json:"end_frame"`
	SourceMs    int64  `json:"shot_duration_ms,omitempty"`
	SourceStart int64  `json:"source_start_ms"`
	SourceEnd   int64  `json:"source_end_ms"`
	Loop        bool   `json:"loop"`
}

type renderManifest struct {
	Mode       string            `json:"mode"`
	Encoder    string            `json:"encoder"`
	FPS        int               `json:"fps"`
	Model      string            `json:"script_model"`
	Voice      string            `json:"voice"`
	Engine     string            `json:"tts_engine,omitempty"`
	Rate       int               `json:"requested_rate_pct"`
	Seconds    float64           `json:"tts_seconds,omitempty"`
	ExpectedMs int64             `json:"expected_ms"`
	Audio      []audioassets.Use `json:"audio_assets,omitempty"`
	Cuts       []renderCut       `json:"cuts"`
}

func (m renderManifest) encode() string {
	// All fields originate from integral durations and strings.
	raw, _ := json.Marshal(m)
	return string(raw)
}

func frameAt(ms int64) int64 { return (ms*30 + 500) / 1000 }

func montage(segments []segment, voice storyVoice, model string) (renderManifest, []map[string]any) {
	m := renderManifest{Mode: "multi_scene", FPS: 30, Model: model, Voice: voice.model, Engine: voice.engine, Rate: voice.rate, Seconds: voice.seconds, ExpectedMs: int64(math.Round(voice.seconds * 1000))}
	var pos int64
	scenes := make([]map[string]any, len(segments))
	for i, s := range segments {
		end := pos + s.DurationMs
		cut := renderCut{Shot: s.ShotID, Scene: s.Scene, Start: pos, End: end, First: frameAt(pos), Limit: frameAt(end), SourceMs: s.SourceMs, SourceEnd: min(s.SourceMs, s.DurationMs), Loop: s.DurationMs > s.SourceMs}
		m.Cuts = append(m.Cuts, cut)
		scenes[i] = map[string]any{"shot_path": s.ShotPath, "duration_ms": s.DurationMs, "frames": cut.Limit - cut.First}
		pos = end
	}
	return m, scenes
}

func donorManifest(id string, w renderWindow, model, encoder string) string {
	ms := w.EndMs - w.StartMs
	cut := renderCut{Shot: id, SourceStart: w.StartMs, SourceEnd: w.EndMs, End: ms, Limit: frameAt(ms)}
	return renderManifest{Mode: "clip", Encoder: encoder, FPS: 30, Voice: "source", Model: model, ExpectedMs: ms, Cuts: []renderCut{cut}}.encode()
}
