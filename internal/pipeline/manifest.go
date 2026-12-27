package pipeline

import (
	"encoding/json"
	"math"

	"farms/internal/audioassets"
	"farms/internal/direction"
	"farms/internal/drama"
	"farms/internal/staging"
)

// Cuts use half-open output intervals. Frame boundaries are rounded cumulatively,
// never per shot, so rounding cannot accumulate across the narration.
type renderCut struct {
	Shot        string `json:"shot_id,omitempty"`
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
	// Node Studio: the pauses VAD removed and the music mix the brand chose.
	VADPauseMs int                 `json:"vad_pause_ms,omitempty"`
	VADCuts    [][2]int64          `json:"vad_cuts,omitempty"`
	MusicPct   *int                `json:"music_volume_pct,omitempty"`
	Ducking    *bool               `json:"ducking,omitempty"`
	OverlaysMS map[string][2]int64 `json:"overlays_ms,omitempty"`
	Mascot     string              `json:"mascot,omitempty"`
	MascotSide string              `json:"mascot_side,omitempty"`
	// Stage is what every planned scene really became, HostProblem is why the host is not in the video.
	Stage       []stageCut `json:"stage,omitempty"`
	HostProblem string     `json:"mascot_problem,omitempty"`
	// Layout is where the drawn things stand, for the check of the finished file.
	Layout     []sceneLayout `json:"layout,omitempty"`
	PunchIns   int           `json:"punch_ins,omitempty"`
	RenderedMS int64         `json:"rendered_ms,omitempty"`
	// Speech is how the narration was made and checked, Beats the delivery of every scene, Captions the measured
	// subtitles and Drift the largest distance between a cut and the voice of its scene.
	Speech   *voiceReport   `json:"speech,omitempty"`
	Beats    []drama.Beat   `json:"beats,omitempty"`
	Captions *captionReport `json:"captions,omitempty"`
	Drift    int64          `json:"drift_ms,omitempty"`
	// Composition is known only for donor clips, and only when the local detector works.
	Composition *composition `json:"composition,omitempty"`
	Frame       *donorFrame  `json:"donor_frame,omitempty"`
}

func (m renderManifest) encode() string {
	// All fields originate from integral durations and strings.
	raw, _ := json.Marshal(m)
	return string(raw)
}

func frameAt(ms int64) int64 { return (ms*30 + 500) / 1000 }

func montage(segments []segment, voice storyVoice, model, language string) (renderManifest, []map[string]any) {
	m := renderManifest{Mode: "multi_scene", FPS: 30, Model: model, Voice: voice.model, Engine: voice.engine, Rate: voice.rate, Seconds: voice.seconds,
		ExpectedMs: int64(math.Round(voice.seconds * 1000)), VADCuts: voice.cuts, Speech: voice.report, Beats: voice.beats}
	if len(voice.cuts) > 0 || voice.pauseMs > 0 {
		m.VADPauseMs = voice.pauseMs
	}
	var pos int64
	scenes := make([]map[string]any, len(segments))
	last := 0
	for i, s := range segments {
		end := pos + s.DurationMs
		cut := renderCut{Shot: s.ShotID, Scene: s.Scene, Start: pos, End: end, First: frameAt(pos), Limit: frameAt(end), SourceMs: s.SourceMs, SourceEnd: min(s.SourceMs, s.DurationMs), Loop: s.ShotID != "" && s.DurationMs > s.SourceMs}
		m.Cuts = append(m.Cuts, cut)
		scenes[i] = map[string]any{"shot_path": s.ShotPath, "duration_ms": s.DurationMs, "source_ms": s.SourceMs, "frames": cut.Limit - cut.First}
		if s.Show != nil {
			scenes[i]["scene"], scenes[i]["show"], scenes[i]["emotion"] = s.Scene, s.Show.Type, s.Show.Emotion
			if s.Show.Graphic != nil && s.Show.Type == staging.Scheme {
				scenes[i]["graphic"] = s.Show.Graphic
			}
			if camera := staging.ActOf(s.Show.Emotion).Camera; camera != "" && s.Show.Type != staging.Shot {
				scenes[i]["camera"] = camera
			}
		}
		if n := s.Scene; n > 0 && n <= len(voice.beats) {
			b := voice.beats[n-1]
			scenes[i]["beat"] = map[string]any{"hold": b.Hold, "accent": b.Accent && n != last, "music": b.Music}
			last = n
		}
		if note := direction.LabelText(s.Label, language, s.Year); note != "" {
			scenes[i]["note"] = note
		}
		pos = end
	}
	return m, scenes
}

// moveCuts records the cuts the renderer has put on the beats of the music. The total length stays.
func (m *renderManifest) moveCuts(lengths []int64) {
	if len(lengths) != len(m.Cuts) || len(lengths) == 0 {
		return
	}
	var total int64
	for _, ms := range lengths {
		total += ms
	}
	if total != m.Cuts[len(m.Cuts)-1].End {
		return
	}
	var pos int64
	for i, ms := range lengths {
		c := &m.Cuts[i]
		c.Start, c.End, c.First, c.Limit = pos, pos+ms, frameAt(pos), frameAt(pos+ms)
		c.SourceEnd, c.Loop = min(c.SourceMs, ms), c.Shot != "" && ms > c.SourceMs
		pos += ms
	}
}

func donorManifest(id string, w renderWindow, model, encoder string, seen *composition, frame *donorFrame, captions *captionReport) string {
	ms := w.EndMs - w.StartMs
	cut := renderCut{Shot: id, SourceStart: w.StartMs, SourceEnd: w.EndMs, End: ms, Limit: frameAt(ms)}
	return renderManifest{Mode: "clip", Encoder: encoder, FPS: 30, Voice: "source", Model: model, ExpectedMs: ms, Cuts: []renderCut{cut}, Composition: seen, Frame: frame, Captions: captions}.encode()
}
