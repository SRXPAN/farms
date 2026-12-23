package pipeline

import (
	"encoding/json"

	"farms/internal/db"
	"farms/internal/qc"
)

// Retry only reports whose entire failure set can be addressed in rendering.
func repairScript(v db.Variant, rep qc.Report) (string, bool) {
	retry, replace := false, false
	for _, check := range rep.Checks {
		if check.OK {
			continue
		}
		switch check.Name {
		case "opening", "freeze":
			replace = true
		case "audio", "sync":
		default:
			return "", false
		}
		retry = true
	}
	if !replace || v.RecipeID != db.TopicRecipeID {
		return v.ScriptJSON, retry
	}
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || len(sb.ShotIDs) == 0 || len(sb.ShotIDs) != len(sb.Scenes) {
		return "", false
	}
	// Swap two reserved shots without changing the order of narration or
	// consuming a new shot slot. A single-shot story still gets a CPU encode.
	for i, id := range sb.ShotIDs {
		if id == sb.ShotIDs[0] {
			continue
		}
		sb.ShotIDs[0], sb.ShotIDs[i] = sb.ShotIDs[i], sb.ShotIDs[0]
		sb.Scenes[0].Shot, sb.Scenes[i].Shot = sb.Scenes[i].Shot, sb.Scenes[0].Shot
		raw, err := json.Marshal(sb)
		return string(raw), err == nil
	}
	return v.ScriptJSON, true
}

func (e *Engine) renderEncoder(v db.Variant) string {
	var m struct {
		Rebuild bool `json:"qc_rebuild"`
	}
	if json.Unmarshal([]byte(v.RenderManifest), &m) == nil && m.Rebuild {
		return "libx264"
	}
	return e.Config.FFMPEGEncoder
}
