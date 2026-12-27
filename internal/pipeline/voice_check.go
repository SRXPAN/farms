package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/qc"
	"farms/internal/runner"
	"farms/internal/speech"
)

const (
	minTailMs  = 100 // silence after the last word, less sounds cut off
	oddPauseMs = 900 // a gap between words nobody has planned
)

// saidLine is one line on the finished timeline.
type saidLine struct {
	Scene   int    `json:"scene"`
	Who     string `json:"who"`
	StartMs int64  `json:"start_ms"`
	EndMs   int64  `json:"end_ms"`
	Rate    int    `json:"rate_pct"`
	PauseMs int    `json:"pause_ms"`
	Reused  bool   `json:"reused,omitempty"` // the recording of an earlier run
}

// voiceReport is what is known about a narration by measuring it. It replaces no listening.
type voiceReport struct {
	Mode     string         `json:"mode"`
	Guest    string         `json:"guest_voice,omitempty"`
	Spoken   int            `json:"spoken"` // lines recorded in this run
	TailMs   int64          `json:"tail_ms"`
	Lines    []saidLine     `json:"lines"`
	Problems []string       `json:"problems,omitempty"`
	Control  *speech.Result `json:"control,omitempty"`
	Skipped  string         `json:"control_skipped,omitempty"`
}

// inspectVoice compares the finished timeline with the plan.
func (p *voicePlan) inspectVoice(data map[string]any, words []ttsWord, totalMs int64) (voiceReport, error) {
	r := voiceReport{Mode: strVal(data, "mode"), Guest: strVal(data, "guest_voice"), Spoken: int(floatVal(data, "synthesized"))}
	raw, _ := json.Marshal(data["lines"])
	if json.Unmarshal(raw, &r.Lines) != nil || len(r.Lines) != len(p.Lines) {
		return r, errors.New("TTS: репліки не збігаються з планом")
	}
	wide := map[int]bool{} // words that start a line
	at := 0
	for i, l := range r.Lines {
		want := p.Lines[i]
		if l.Scene != want.Scene || l.Who != want.Who || l.EndMs <= l.StartMs || i > 0 && l.StartMs < r.Lines[i-1].EndMs {
			return r, fmt.Errorf("TTS: репліка %d не на своєму місці", i+1)
		}
		wide[at] = true
		at += len(want.Tokens)
	}
	if lost, _ := data["missing"].([]any); len(lost) > 0 {
		var list []string
		for _, w := range lost[:min(5, len(lost))] {
			list = append(list, fmt.Sprintf("«%v»", w))
		}
		r.Problems = append(r.Problems, fmt.Sprintf("голос не підтвердив слова: %s", strings.Join(list, ", ")))
	}
	for i := 1; i < len(words); i++ {
		if gap := words[i].StartMs - words[i-1].EndMs; gap > oddPauseMs && !wide[i] {
			r.Problems = append(r.Problems, fmt.Sprintf("пауза %.1f с перед «%s» на %.1f с", float64(gap)/1000, words[i].Word, float64(words[i-1].EndMs)/1000))
		}
	}
	if r.TailMs = totalMs - words[len(words)-1].EndMs; r.TailMs < minTailMs {
		r.Problems = append(r.Problems, fmt.Sprintf("обрізаний кінець: після останнього слова %d мс", r.TailMs))
	}
	return r, nil
}

// controlVoice listens to the narration with the local Whisper, before any music is under it. The answer is
// kept next to the voice, so the same recording is recognized once.
func (e *Engine) controlVoice(ctx context.Context, p voicePlan, language, workdir, audio string) (*speech.Result, error) {
	sum, err := voiceFileSum(workdir, audio)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(workdir, "voice_control.json")
	var kept struct {
		Audio string         `json:"audio"`
		Heard []speech.Heard `json:"heard"`
	}
	if raw, err := os.ReadFile(path); err != nil || json.Unmarshal(raw, &kept) != nil || kept.Audio != sum {
		tx, err := e.hear(ctx, language, workdir, audio)
		if err != nil {
			return nil, err
		}
		kept.Audio, kept.Heard = sum, nil
		for _, s := range tx.Segments {
			for _, w := range s.Words {
				kept.Heard = append(kept.Heard, speech.Heard{Word: w.Word, Prob: w.Prob, At: w.StartMs})
			}
		}
		raw, _ := json.Marshal(kept)
		if err := llm.WriteAtomic(path, raw); err != nil {
			return nil, err
		}
	}
	var tokens []speech.Token
	for _, l := range p.Lines {
		tokens = append(tokens, l.Tokens...)
	}
	got := speech.Compare(tokens, kept.Heard, language, p.Dict)
	return &got, nil
}

// heardFile is the part of a transcript a comparison needs.
type heardFile struct {
	Segments []struct {
		Words []struct {
			StartMs int64   `json:"start_ms"`
			Word    string  `json:"word"`
			Prob    float64 `json:"prob"`
		} `json:"words"`
	} `json:"segments"`
}

func (e *Engine) hear(ctx context.Context, language, workdir, audio string) (heardFile, error) {
	var tx heardFile
	dir := filepath.Join(e.Root, "adapters", "ingestion", "faster_whisper")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return tx, err
	}
	const item = "voice_control"
	out := filepath.Join(workdir, "voice_transcript.json")
	defer os.Remove(out)
	err = e.whisper(ctx, manifest, models.AdapterRequest{JobID: item, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: workdir,
		Payload: map[string]any{"model": "small"},
		Items:   []models.AdapterRequestItem{{ItemID: item, Payload: map[string]any{"source_id": item, "audio_path": audio, "output_path": out, "language": speechKey(language)[:2]}}},
	}, out, &tx)
	return tx, err
}

// checkVoice adds the control transcription when the brand has asked for it. A missing recognizer is said
// aloud and stops nothing.
func (e *Engine) checkVoice(ctx context.Context, p voicePlan, r *voiceReport, language, workdir, audio string, sum *RunSummary) {
	if !p.Check {
		return
	}
	got, err := e.controlVoice(ctx, p, language, workdir, audio)
	if err != nil {
		r.Skipped = "контрольне розпізнавання не виконано"
		e.warn(sum, r.Skipped, "err", err)
		return
	}
	r.Control = got
}

// hint asks a person to listen. The verdict of the file stays, but such a video never approves itself.
func (r *voiceReport) hint() (qc.Check, bool) {
	if r == nil {
		return qc.Check{}, false
	}
	list := append([]string{}, r.Problems...)
	if r.Control != nil {
		for i, d := range r.Control.Doubts {
			if i == 4 {
				list = append(list, fmt.Sprintf("і ще %d", len(r.Control.Doubts)-i))
				break
			}
			list = append(list, fmt.Sprintf("%.1f с: у тексті «%s», почуто «%s»", float64(d.At)/1000, d.Want, d.Heard))
		}
	}
	return qc.Check{Name: "voice_text", Detail: strings.Join(list, "; ")}, len(list) > 0
}
