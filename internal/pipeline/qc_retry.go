package pipeline

import (
	"context"
	"encoding/json"
	"math"
	"slices"

	"farms/internal/db"
	"farms/internal/qc"
)

// repairHistory is the part of render_manifest that survives rebuilds (db.QueueQCRebuild).
type repairHistory struct {
	Rebuild bool          `json:"qc_rebuild"`
	Repairs []db.QCRepair `json:"qc_repairs"`
}

func repairsOf(v db.Variant) (h repairHistory) {
	_ = json.Unmarshal([]byte(v.RenderManifest), &h)
	return h
}

func (h repairHistory) rejected() map[string]bool {
	out := map[string]bool{}
	for _, r := range h.Repairs {
		for _, id := range r.Rejected {
			out[id] = true
		}
	}
	return out
}

// lufs returns the latest corrected mix target, or the brand's own one.
func (h repairHistory) lufs(brand float64) float64 {
	for _, r := range slices.Backward(h.Repairs) {
		if r.TargetLUFS != nil {
			return *r.TargetLUFS
		}
	}
	return brand
}

// revoice asks for a new narration only for the rebuild that follows a silent one.
func (h repairHistory) revoice() bool {
	return h.Rebuild && len(h.Repairs) > 0 && h.Repairs[len(h.Repairs)-1].Revoice
}

// planRepair accepts only reports whose entire failure set can be addressed in rendering. The first
// attempt may simply encode again on the CPU, a further one must change something.
func (e *Engine) planRepair(ctx context.Context, v db.Variant, rep qc.Report, m renderManifest) (script string, r db.QCRepair, ok bool, err error) {
	var at []float64
	audio, retry := false, false
	for _, check := range rep.Checks {
		if check.OK {
			continue
		}
		switch check.Name {
		case "opening":
			at = append(at, defectAt(rep, func(m *qc.Measure) float64 { return m.OpeningAt }))
		case "freeze":
			at = append(at, defectAt(rep, func(m *qc.Measure) float64 { return m.FreezeAt }))
		case "picture":
			if v.RecipeID != db.TopicRecipeID || rep.Measure == nil || rep.Measure.Width == 0 {
				return "", r, false, nil
			}
			at = append(at, rep.Measure.BlackAt)
		case "audio":
			audio = true
		case "sync":
		default:
			return "", r, false, nil
		}
		retry = true
	}
	history := repairsOf(v)
	first := len(history.Repairs) == 0
	if !retry || v.RecipeID != db.TopicRecipeID {
		return v.ScriptJSON, r, retry && first, nil
	}
	changed := false
	if audio {
		brand := e.studioOf(ctx, v.BrandID).VoiceLUFS
		if t, found := correctedLUFS(rep, history.lufs(brand)); found {
			r.TargetLUFS, changed = &t, true
		} else if rep.Measure == nil || rep.Measure.PeakDB == nil || rep.Measure.LUFS == nil {
			r.Revoice, changed = true, true
		}
	}
	script = v.ScriptJSON
	if len(at) > 0 {
		var sb topicStoryboard
		if json.Unmarshal([]byte(script), &sb) != nil || len(sb.ShotIDs) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
			return "", r, false, nil
		}
		if sb.directed() {
			r.Rejected = replacePicked(&sb, m.Cuts, at, history.rejected())
		} else {
			pool, err := e.Store.EditorialShots(ctx, sb.TopicID, v.ID)
			if err != nil {
				return "", r, false, err
			}
			r.Rejected = replaceShots(&sb, pool, m.Cuts, at, history.rejected())
		}
		if len(r.Rejected) > 0 {
			changed = true
		} else if first && !sb.directed() {
			changed = swapOpening(&sb) || changed
		}
		raw, err := json.Marshal(sb)
		if err != nil {
			return "", r, false, err
		}
		script = string(raw)
	}
	return script, r, changed || first, nil
}

func defectAt(rep qc.Report, field func(*qc.Measure) float64) float64 {
	if rep.Measure == nil {
		return 0
	}
	return field(rep.Measure)
}

// correctedLUFS moves the loudnorm target by the measured miss, inside what the renderer accepts.
func correctedLUFS(rep qc.Report, target float64) (float64, bool) {
	t := rep.Thresholds
	if rep.Measure == nil || rep.Measure.LUFS == nil || *rep.Measure.LUFS >= t.MinLUFS && *rep.Measure.LUFS <= t.MaxLUFS {
		return 0, false
	}
	next := math.Round((target+(t.MinLUFS+t.MaxLUFS)/2-*rep.Measure.LUFS)*10) / 10
	next = max(-18, min(-10, next))
	return next, next != target
}

// replaceShots swaps every shot shown at a defect for the best spare one. It returns the shots to
// ban, or nothing when no spare is left.
func replaceShots(sb *topicStoryboard, pool []db.TopicShot, cuts []renderCut, at []float64, banned map[string]bool) []string {
	shown := slices.Clone(sb.ShotIDs)
	for _, c := range cuts {
		shown = append(shown, c.Shot)
	}
	spare := newSpareShots(pool, shown, banned)
	if len(spare.shots) == 0 { // continuation shots can be replanned, so they are the last reserve
		spare = newSpareShots(pool, sb.ShotIDs, banned)
	}
	tags := shotTags(pool)
	var bad []string
	for _, sec := range at {
		cut, ok := cutAt(cuts, int64(sec*1000))
		if !ok || slices.Contains(bad, cut.Shot) {
			continue
		}
		scene := slices.Index(sb.ShotIDs, cut.Shot)
		if scene < 0 { // a filler: the render picks another one by itself
			if spare.without(cut.Shot); len(spare.shots) > 0 {
				bad = append(bad, cut.Shot)
			}
			continue
		}
		spare.without(cut.Shot)
		next, found := spare.take(sb.Scenes[scene], tags[cut.Shot], cut.End-cut.Start)
		if !found {
			continue
		}
		for i, id := range sb.ShotIDs {
			if id == cut.Shot {
				sb.ShotIDs[i] = next.ID
			}
		}
		bad = append(bad, cut.Shot)
	}
	return bad
}

// cutAt finds the scene on the screen at a measured time. A defect starts with a frame, and the first frame of a
// scene may begin a few milliseconds before its planned time: then the shot beside the bad one would be replaced.
func cutAt(cuts []renderCut, ms int64) (renderCut, bool) {
	frame := (ms*30 + 29) / 1000 // the time is cut to whole milliseconds
	for _, c := range cuts {
		if c.Limit > 0 && frame >= c.First && frame < c.Limit || c.Limit == 0 && ms >= c.Start && ms < c.End {
			return c, true
		}
	}
	return renderCut{}, false
}

// swapOpening is the reserve route without spare shots: it exchanges two reserved shots, keeping
// the narration order. A single-shot story still gets a CPU encode.
func swapOpening(sb *topicStoryboard) bool {
	for i, id := range sb.ShotIDs {
		if id != sb.ShotIDs[0] {
			sb.ShotIDs[0], sb.ShotIDs[i] = sb.ShotIDs[i], sb.ShotIDs[0]
			sb.Scenes[0].Shot, sb.Scenes[i].Shot = sb.Scenes[i].Shot, sb.Scenes[0].Shot
			return true
		}
	}
	return false
}

func (e *Engine) renderEncoder(v db.Variant) string {
	if repairsOf(v).Rebuild {
		return "libx264"
	}
	return e.Config.FFMPEGEncoder
}
