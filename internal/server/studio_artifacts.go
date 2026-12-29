package server

import (
	"context"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"

	"farms/internal/db"
)

// Resolve only DB-owned paths. A retired temp file and a missing manifest are
// independent cases. Never rewrite a variant just to serve an exported copy.
func (s *Server) visitStudioMedia(ctx context.Context, brand string, visit func(db.VariantView) bool) error {
	const page = 32
	var before, last string
	for brand != "" {
		list, err := s.opts.Store.StudioPage(ctx, brand, before, last, page)
		if err != nil || len(list) == 0 {
			return err
		}
		candidates := make([]string, 0, len(list))
		for _, v := range list {
			if v.PubID != "" && (!s.available(deref(v.VideoPath)) || !s.available(deref(v.CoverPath))) {
				candidates = append(candidates, v.ID)
			}
		}
		dirs, err := s.packageDirs(ctx, candidates)
		if err != nil {
			return err
		}
		for _, v := range list {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if dir := dirs[v.ID]; dir != "" {
				if !s.available(deref(v.VideoPath)) {
					video := filepath.Join(dir, "video.mp4")
					v.VideoPath = &video
				}
				if !s.available(deref(v.CoverPath)) {
					cover := filepath.Join(dir, "cover.jpg")
					v.CoverPath = &cover
				}
			}
			if visit(v) {
				return nil
			}
		}
		if len(list) < page {
			break
		}
		tail := list[len(list)-1]
		before, last = tail.UpdatedAt, tail.ID
	}
	return nil
}

// Keep a saved QC report even if the package expired. When opening a studio,
// show the most recent playable item first, including pre-QC exports.
func (s *Server) studioVideos(ctx context.Context, brand, id string, limit int, reports bool) ([]db.VariantView, error) {
	var playable, history []db.VariantView
	err := s.visitStudioMedia(ctx, brand, func(v db.VariantView) bool {
		if id != "" && id != v.ID {
			return false
		}
		if s.available(deref(v.VideoPath)) {
			playable = append(playable, v)
		} else if reports && len(history) < limit && v.QCReport != "" && v.QCReport != "{}" {
			history = append(history, v)
		}
		return id != "" || len(playable) == limit
	})
	return append(playable, history[:min(len(history), limit-len(playable))]...), err
}

type voiceScript struct {
	VariantID string   `json:"variant_id"`
	Lines     []string `json:"lines"`
	// The person of the donor speaks: there is nothing to say again.
	Author bool `json:"author_voice"`
}

func scriptLines(v db.VariantView) *voiceScript {
	var raw struct {
		Scenes []struct {
			Narration string `json:"narration"`
		} `json:"scenes"`
	}
	if json.Unmarshal([]byte(v.ScriptJSON), &raw) != nil {
		return nil
	}
	var lines []string
	for _, scene := range raw.Scenes {
		if line := strings.TrimSpace(scene.Narration); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return &voiceScript{v.ID, lines, v.RecipeID != db.TopicRecipeID}
}

// A script can be newer than the last audio. Report both IDs, and never
// describe the mixed soundtrack as an isolated TTS recording.
func (s *Server) latestVoice(ctx context.Context, brand string) (*voiceScript, *voiceView, error) {
	var script *voiceScript
	var voice, meta *voiceView
	var export *db.VariantView
	err := s.visitStudioMedia(ctx, brand, func(v db.VariantView) bool {
		if script == nil {
			script = scriptLines(v)
		}
		if voice != nil {
			return script != nil
		}
		// A donor's original dialogue is not a synthesized voice.
		if v.RecipeID != db.TopicRecipeID && v.TTSDurationSec == nil && manifestOf(v).Engine == "" {
			return false
		}
		current := s.narration(ctx, v)
		if current.Audio != "" {
			voice = &current
			return script != nil
		}
		if meta == nil && current.DurationMs > 0 {
			meta = &current
		}
		if export == nil && s.available(deref(v.VideoPath)) {
			export = &v
		}
		return false
	})
	// Decode at most one export, only when no separate narration survives.
	if err == nil && voice == nil && export != nil {
		if mixed := s.recording(ctx, *export); mixed.Audio != "" {
			voice = &mixed
		}
	}
	if voice == nil {
		voice = meta
	}
	return script, voice, err
}

func (s *Server) narration(ctx context.Context, v db.VariantView) voiceView {
	m := manifestOf(v)
	view := voiceView{VariantID: v.ID, Kind: "metadata", Engine: m.Engine, Voice: m.Voice, RatePct: m.Rate,
		VADPauseMs: m.VADPauseMs, VADCuts: m.VADCuts, VADKnown: m.VADCuts != nil || m.TrimmedMs > 0}
	if view.VADCuts == nil {
		view.VADCuts = [][2]int64{}
	}
	for _, c := range view.VADCuts {
		view.TrimmedMs += c[1]
	}
	view.TrimmedMs = max(view.TrimmedMs, m.TrimmedMs)
	if m.Seconds > 0 {
		view.DurationMs = int64(math.Round(m.Seconds * 1000))
	} else if v.TTSDurationSec != nil {
		view.DurationMs = int64(math.Round(*v.TTSDurationSec * 1000))
	}
	if p := s.narrationPath(v); s.available(p) {
		if peaks, ms, err := s.audioPeaks(ctx, p); err == nil && ms > 0 {
			view.Kind, view.Audio = "narration", "/media/studio/voice/"+v.ID
			view.Peaks, view.DurationMs = peaks, ms
		}
	}
	if v.QCReport != "" && v.QCReport != "{}" {
		var rep struct {
			Measure struct {
				LUFS *float64 `json:"lufs"`
			} `json:"measure"`
		}
		if json.Unmarshal([]byte(v.QCReport), &rep) == nil && rep.Measure.LUFS != nil {
			view.LUFS = rep.Measure.LUFS
		}
	}
	return view
}

func (s *Server) recording(ctx context.Context, v db.VariantView) voiceView {
	view := s.narration(ctx, v)
	if video := deref(v.VideoPath); video != "" && view.Audio == "" {
		if track, err := s.soundtrack(ctx, video); err == nil {
			view.Kind, view.Audio = "mix", "/media/studio/mix/"+v.ID
			view.Peaks, view.DurationMs = track.peaks, track.ms
		}
	}
	return view
}
