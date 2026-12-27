package pipeline

import (
	"fmt"
	"strings"

	"farms/internal/qc"
)

// captionReport is what the renderer has measured on the finished subtitles.
type captionReport struct {
	Count      int           `json:"count"`
	Flashes    []captionNote `json:"flashes"`    // shown for less than half a second
	Exceptions int           `json:"exceptions"` // short cries that may be
	Fast       []captionNote `json:"fast"`
	Splits     []captionNote `json:"splits"` // words torn from what they belong to
	Covers     []captionNote `json:"covers,omitempty"`
	Overlaps   int           `json:"overlaps"`
	Late       int           `json:"late"`
	MaxCPS     float64       `json:"max_cps"`
	LimitCPS   float64       `json:"limit_cps"`
	Widest     int           `json:"widest_px"`
	Room       int           `json:"room_px"`
	Rows       int           `json:"rows"`
	Longest    string        `json:"longest"`
}

type captionNote struct {
	At   int64   `json:"at_ms"`
	Ms   int64   `json:"ms,omitempty"`
	CPS  float64 `json:"cps,omitempty"`
	Text string  `json:"text"`
}

// hint lists the subtitles worth a look. The voice is fast in many good videos, so it changes no verdict.
func (r *captionReport) hint() (qc.Check, bool) {
	if r == nil {
		return qc.Check{}, false
	}
	var list []string
	say := func(what string, notes []captionNote) {
		if len(notes) > 0 {
			list = append(list, fmt.Sprintf("%s: %d, перший на %.1f с «%s»", what, len(notes), float64(notes[0].At)/1000, notes[0].Text))
		}
	}
	say("коротші за 0,5 с", r.Flashes)
	say("зашвидкі для читання", r.Fast)
	say("розірване словосполучення", r.Splits)
	say("закривають важливе", r.Covers)
	if r.Overlaps+r.Late > 0 {
		list = append(list, "титри накладаються або виходять за кінець")
	}
	if r.Widest > r.Room {
		list = append(list, "рядок ширший за безпечне поле")
	}
	return qc.Check{Name: "captions", Detail: strings.Join(list, "; ")}, len(list) > 0
}

// maxDriftMs is how far a cut may stand from the voice of its scene: the beat of the music moves it by less.
const maxDriftMs = 250

// drift measures the largest distance between the start of a scene in the file and in the voice.
func (m *renderManifest) drift(spans []span) int64 {
	var out int64
	seen := 0
	for i, c := range m.Cuts {
		n := c.Scene
		if n == 0 {
			n = i + 1
		}
		if n == seen || n > len(spans) {
			continue
		}
		seen = n
		out = max(out, c.Start-spans[n-1].StartMs, spans[n-1].StartMs-c.Start)
	}
	return out
}

func (m renderManifest) driftHint() (qc.Check, bool) {
	return qc.Check{Name: "sync", Detail: fmt.Sprintf("межа сцени відходить від голосу на %d мс", m.Drift)}, m.Drift > maxDriftMs
}

// turns tells the renderer who speaks when, so only one mouth moves at a time.
func (r *voiceReport) turns(extras map[string]any) {
	mascot, _ := extras["mascot"].(map[string]any)
	if r == nil || mascot == nil {
		return
	}
	scenes, _ := mascot["scenes"].([]map[string]any)
	for i := range scenes {
		if scenes[i]["show"] != "dialogue" {
			continue
		}
		var turns []map[string]any
		for _, l := range r.Lines {
			if l.Scene == i+1 {
				turns = append(turns, map[string]any{"who": l.Who, "start_ms": l.StartMs, "end_ms": l.EndMs})
			}
		}
		scenes[i]["turns"] = turns
	}
}
