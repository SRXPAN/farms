package pipeline

import (
	"encoding/json"
	"math"

	"farms/internal/db"
	"farms/internal/verdict"
)

// smallerCaptions is what one repair of the subtitles takes from their size.
const smallerCaptions = 0.85

// planMend turns the reasons of one check into the next montage. The text, the voice and the choice of a person stay
// as they are. It refuses when a reason needs a person, or when the last attempt has changed nothing for the better.
func planMend(v db.Variant, m renderManifest, r FinalReport) (script string, next db.QCRepair, ok bool) {
	open := r.Repairs()
	if len(open) == 0 {
		return "", next, false
	}
	history := repairsOf(v)
	if n := len(history.Repairs); n > 0 {
		if last := history.Repairs[n-1]; len(last.Keys) > 0 && !verdict.Better(last.Keys, r.Verdict) {
			return "", next, false
		}
	}
	next = db.QCRepair{Score: r.Score, Keys: r.Keys()}
	script = v.ScriptJSON
	var shots []float64
	for _, f := range open {
		next.Reasons = append(next.Reasons, f.Why)
		switch f.Action {
		case verdict.Reshoot:
			shots = append(shots, float64(f.At)/1000)
		case verdict.Relayout:
			next.Captions = history.captions() * smallerCaptions
		default:
			next.Redraw = true
		}
	}
	if len(shots) == 0 {
		return script, next, true
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(script), &sb) != nil || !sb.directed() || len(sb.ShotIDs) != len(sb.Scenes) {
		return "", next, false
	}
	next.Rejected = replacePicked(&sb, m.Cuts, shots, history.rejected())
	if len(next.Rejected) == 0 { // no spare shot has passed the same rules
		return "", next, false
	}
	raw, err := json.Marshal(sb)
	return string(raw), next, err == nil
}

// captions is the share of the brand's subtitle size after the repairs so far.
func (h repairHistory) captions() float64 {
	share := 1.0
	for _, r := range h.Repairs {
		if r.Captions > 0 {
			share = r.Captions
		}
	}
	return share
}

// shrink applies the share to the style the renderer gets.
func (h repairHistory) shrink(extras map[string]any) {
	share := h.captions()
	style, _ := extras["sub_style"].(map[string]any)
	if size, ok := style["size"].(int); ok && share < 1 {
		style["size"] = int(math.Round(float64(size) * share))
	}
}
