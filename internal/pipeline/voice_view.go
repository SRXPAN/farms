package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/runner"
	"farms/internal/speech"
)

// VoiceView shows how one video is spoken and what a change of the settings would record again.
type VoiceView struct {
	Variant  string         `json:"variant_id"`
	Revision string         `json:"revision"`
	Status   string         `json:"status"`
	Mode     string         `json:"mode"`
	Guest    string         `json:"guest_voice,omitempty"`
	Fresh    int            `json:"fresh"` // lines to record, the others come from the last run
	Words    int            `json:"words"` // words in them
	Lines    []VoiceLine    `json:"lines"`
	Gap      string         `json:"gap,omitempty"`
	Problems []string       `json:"problems"` // measured on the finished voice
	Control  *speech.Result `json:"control,omitempty"`
	Skipped  string         `json:"control_skipped,omitempty"`
	Captions *captionReport `json:"captions,omitempty"`
	DriftMs  int64          `json:"drift_ms,omitempty"`
	Seconds  float64        `json:"seconds,omitempty"`
	Audio    bool           `json:"audio"` // the finished narration is still on the disk
}

// VoiceLine is one line: what is written, what is said and where it stands.
type VoiceLine struct {
	Scene   int            `json:"scene"`
	Who     string         `json:"who"`
	Role    string         `json:"role,omitempty"`
	Text    string         `json:"text"`
	Said    []speech.Token `json:"said"` // only the words read otherwise than written
	Rate    int            `json:"rate_pct"`
	Delta   int            `json:"role_pct"`
	PauseMs int            `json:"pause_ms"`
	Kept    bool           `json:"kept"`
	StartMs int64          `json:"start_ms"`
	EndMs   int64          `json:"end_ms"`
}

// VoiceDraft are the settings on the screen of the studio.
type VoiceDraft struct {
	Studio  db.StudioBrand
	Speech  db.SpeechStyle
	VADTrim bool
}

// OpenVoice plans the voice of a video with unsaved settings and starts nothing.
func OpenVoice(ctx context.Context, s *db.Store, root string, cfg config.Config, id string, d VoiceDraft) (VoiceView, error) {
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		return VoiceView{}, err
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || len(sb.Scenes) == 0 || v.RecipeID != db.TopicRecipeID {
		return VoiceView{}, errors.New("у цього відео голос донора, а не озвучка")
	}
	brand, err := s.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return VoiceView{}, err
	}
	if root, err = filepath.Abs(root); err != nil {
		return VoiceView{}, err
	}
	e := &Engine{Root: root, Config: cfg, Store: s}
	plan := e.planVoice(brand, sb, d.Studio, d.Speech, d.VADTrim)
	workdir := filepath.Join(root, "temp", v.SourceID, v.ID)
	rate := lastRate(workdir, d.Studio.VoiceRatePct)
	plan.at(rate)
	kept := plan.kept(workdir)
	out := VoiceView{Variant: v.ID, Revision: RemountRevision(v), Status: v.Status, Mode: plan.Mode, Lines: []VoiceLine{}, Problems: []string{}}
	if plan.guest != nil {
		out.Guest = strVal(plan.guest, "voice")
		if out.Guest == "" || plan.base["provider"] == "local" {
			out.Guest = strVal(plan.guest, "local_voice")
		}
		if out.Guest == "" {
			out.Gap = "для діалогу немає другого голосу цієї мови"
		}
	}
	if plan.Mode == voiceWhole { // one recording: any change speaks everything again
		same := false
		preset, pErr := s.VariantPreset(ctx, v.ID)
		if manifest, err := runner.LoadManifest(filepath.Join(root, "adapters", "mutator", "tts", "adapter.json")); err == nil && pErr == nil {
			_, _, same = loadVoice(workdir, voiceKey(plan.payload(d.Studio.VoiceRatePct), preset, manifest.SchemaVersion))
		}
		for i := range kept {
			kept[i] = same
		}
	}
	for i, l := range plan.Lines {
		row := VoiceLine{Scene: l.Scene, Who: l.Who, Text: onScreen(l.Tokens), Said: []speech.Token{}, Rate: l.Rate, Delta: l.role, PauseMs: l.PauseMs, Kept: kept[i]}
		if l.Scene <= len(plan.Beats) {
			row.Role = plan.Beats[l.Scene-1].ID
		}
		for _, t := range l.Tokens {
			if t.Changed() {
				row.Said = append(row.Said, t)
			}
		}
		if plan.Mode == voiceWhole {
			row.Rate, row.Delta = rate, 0
		}
		if !kept[i] {
			out.Fresh++
			out.Words += len(l.Tokens)
		}
		out.Lines = append(out.Lines, row)
	}
	var m renderManifest
	if json.Unmarshal([]byte(v.RenderManifest), &m) == nil {
		out.Captions, out.DriftMs, out.Seconds = m.Captions, m.Drift, m.Seconds
		if r := m.Speech; r != nil {
			out.Problems, out.Control, out.Skipped = append(out.Problems, r.Problems...), r.Control, r.Skipped
			for i := range out.Lines {
				if len(r.Lines) == len(out.Lines) && r.Lines[i].Scene == out.Lines[i].Scene {
					out.Lines[i].StartMs, out.Lines[i].EndMs = r.Lines[i].StartMs, r.Lines[i].EndMs
				}
			}
		}
	}
	out.Audio = isFile(filepath.Join(workdir, "narration.wav")) || isFile(filepath.Join(workdir, "narration.mp3"))
	return out, nil
}

func onScreen(tokens []speech.Token) string {
	parts := make([]string, len(tokens))
	for i, t := range tokens {
		parts[i] = t.Screen
	}
	return strings.Join(parts, " ")
}

// CaptionOrder is the request to measure the subtitles of a finished voice in another look.
func CaptionOrder(ctx context.Context, s *db.Store, root, id, font string, size int) (map[string]any, error) {
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		return nil, errors.New("відео не знайдено")
	}
	if root, err = filepath.Abs(root); err != nil {
		return nil, err
	}
	workdir := filepath.Join(root, "temp", v.SourceID, v.ID)
	raw, err := os.ReadFile(filepath.Join(workdir, voiceCheckpointFile))
	var c voiceCheckpoint
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, errors.New("озвучку цього відео вже прибрано з диска: титри виміряє наступний монтаж")
	}
	words := strVal(c.Data, "words_path")
	if sum, err := voiceFileSum(workdir, words); err != nil || sum != c.Words {
		return nil, errors.New("озвучку цього відео змінено: титри виміряє наступний монтаж")
	}
	return map[string]any{"mode": "captions", "words_path": words, "seconds": floatVal(c.Data, "duration_ms") / 1000, "language": v.Language,
		"sub_style": map[string]any{"font": font, "size": size}}, nil
}

// RemountRevision is empty when a video cannot be made again: it is planned, published or still in work.
func RemountRevision(v db.VariantView) string {
	if v.PubID != "" || v.Status != "REVIEW_BUFFER" && v.Status != "READY" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("remount"+v.ID+v.UpdatedAt+v.Status+v.ScriptJSON)))
}

// Remount makes a finished video once more from the same text and shots. The old verdict goes away with the
// old file, everything that has not changed is reused.
func Remount(ctx context.Context, o PassOptions, id, revision string) (RunSummary, error) {
	var sum RunSummary
	v, err := o.Store.GetVariantView(ctx, id)
	if err != nil {
		return sum, err
	}
	if revision == "" || RemountRevision(v) != revision {
		return sum, ErrScriptChanged
	}
	err = withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		var err error
		sum, err = e.remount(ctx, boot, v.Variant)
		return err
	})
	return sum, err
}

func (e *Engine) remount(ctx context.Context, boot string, v db.Variant) (RunSummary, error) {
	if err := e.Store.ReopenRender(ctx, v, e.now()); err != nil {
		return RunSummary{}, err
	}
	return e.renderOne(ctx, boot, v.ID)
}
