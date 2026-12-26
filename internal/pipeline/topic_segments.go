package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"farms/internal/db"
	"farms/internal/llm"
)

// spareShots are clean shots of the topic that this video does not show yet, least used first.
type spareShots struct{ shots []db.TopicShot }

func newSpareShots(pool []db.TopicShot, inVideo []string, banned map[string]bool) *spareShots {
	s := &spareShots{}
	for _, sh := range pool {
		if !banned[sh.ID] && !slices.Contains(inVideo, sh.ID) {
			s.shots = append(s.shots, sh)
		}
	}
	return s
}

func (s *spareShots) without(id string) {
	s.shots = slices.DeleteFunc(s.shots, func(sh db.TopicShot) bool { return sh.ID == id })
}

// take removes and returns the shot that suits the scene best: Vision tags against the narration
// and the intended shot, then whether it is long enough. Equal shots keep the least-used order.
func (s *spareShots) take(sc storyScene, intended []string, needMs int64) (db.TopicShot, bool) {
	if len(s.shots) == 0 {
		return db.TopicShot{}, false
	}
	text, tags := wordStems(sc.Narration, sc.Mood), wordStems(intended...)
	best, top := 0, -1.0
	for i, sh := range s.shots {
		score := 0.0
		for stem := range wordStems(sh.VisualTags...) {
			if text[stem] {
				score += 3
			}
			if tags[stem] {
				score += 2
			}
		}
		if needMs > 0 {
			score += 2 * min(1, float64(sh.DurationMs)/float64(needMs))
		}
		if score > top+1e-9 {
			best, top = i, score
		}
	}
	sh := s.shots[best]
	s.shots = slices.Delete(s.shots, best, best+1)
	return sh, true
}

// wordStems compares words by their first five letters, enough for plural and case endings.
func wordStems(texts ...string) map[string]bool {
	out := map[string]bool{}
	for _, t := range texts {
		for _, w := range strings.FieldsFunc(strings.ToLower(t), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if r := []rune(w); len(r) >= 3 {
				out[string(r[:min(5, len(r))])] = true
			}
		}
	}
	return out
}

func shotTags(pool []db.TopicShot) map[string][]string {
	out := make(map[string][]string, len(pool))
	for _, sh := range pool {
		out[sh.ID] = sh.VisualTags
	}
	return out
}

// scenePlan is the montage checkpoint of one scene. A rebuild keeps every scene whose shot and
// length did not change, so replacing one shot never reshuffles the rest of the video.
type scenePlan struct {
	Shot  string   `json:"shot"`
	Ms    int64    `json:"ms"`
	Shots []string `json:"shots"`
}

const montagePlanFile = "montage_plan.json"

func loadMontagePlan(workdir string) (plan []scenePlan) {
	if raw, err := os.ReadFile(filepath.Join(workdir, montagePlanFile)); err != nil || json.Unmarshal(raw, &plan) != nil {
		return nil
	}
	return plan
}

// topicSegments turns scene spans into shot segments. A scene longer than its shot is continued
// with further clean shots not used elsewhere in this video (instead of a long visible loop).
func (e *Engine) topicSegments(ctx context.Context, variant string, sb topicStoryboard, spans []span, workdir string, banned map[string]bool) ([]segment, []string, error) {
	pool, err := e.Store.EditorialShots(ctx, sb.TopicID, variant)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[string]db.TopicShot, len(pool))
	for _, sh := range pool {
		if !banned[sh.ID] {
			byID[sh.ID] = sh
		}
	}
	tags := shotTags(pool)
	saved := loadMontagePlan(workdir)
	keep := func(i int) bool {
		if len(saved) != len(spans) || saved[i].Shot != sb.ShotIDs[i] || saved[i].Ms != spans[i].EndMs-spans[i].StartMs || len(saved[i].Shots) == 0 {
			return false
		}
		for k, id := range saved[i].Shots {
			// A continuation shot may have become the main shot of another scene since then.
			if _, ok := byID[id]; !ok || k > 0 && slices.Contains(sb.ShotIDs, id) {
				return false
			}
		}
		return true
	}
	inVideo := slices.Clone(sb.ShotIDs)
	for i := range spans {
		if keep(i) {
			inVideo = append(inVideo, saved[i].Shots...)
		}
	}
	spare := newSpareShots(pool, inVideo, banned)
	var segs []segment
	var used []string
	plan := make([]scenePlan, len(spans))
	for i, sp := range spans {
		plan[i] = scenePlan{Shot: sb.ShotIDs[i], Ms: sp.EndMs - sp.StartMs}
		remaining := plan[i].Ms
		var fill []string
		if keep(i) {
			fill = saved[i].Shots
		}
		next := func(first bool) (db.TopicShot, bool) {
			if n := len(plan[i].Shots); n < len(fill) {
				return byID[fill[n]], true
			}
			if sh, ok := byID[sb.ShotIDs[i]]; first && ok {
				return sh, true
			}
			return spare.take(sb.Scenes[i], tags[sb.ShotIDs[i]], remaining)
		}
		sh, ok := next(true)
		if !ok { // shot deleted or marked bad after the storyboard was written
			return nil, nil, fmt.Errorf("шот сцени %d більше недоступний, а запасних чистих шотів немає", i+1)
		}
		for remaining > 0 {
			chunk := min(remaining, max(sh.DurationMs, minSegmentMs))
			more := len(plan[i].Shots)+1 < len(fill) || len(spare.shots) > 0
			if remaining-chunk < minSegmentMs || !more {
				chunk = remaining // short tail or no spare shots: let the renderer loop this shot
			}
			segs = append(segs, segment{Scene: i + 1, SourceMs: sh.DurationMs, ShotID: sh.ID, ShotPath: sh.FilePath, DurationMs: chunk})
			used = append(used, sh.ID)
			plan[i].Shots = append(plan[i].Shots, sh.ID)
			if remaining -= chunk; remaining > 0 {
				sh, _ = next(false)
			}
		}
	}
	if raw, err := json.Marshal(plan); err == nil {
		// Only a checkpoint: without it the next render plans the montage again.
		_ = llm.WriteAtomic(filepath.Join(workdir, montagePlanFile), raw)
	}
	return segs, used, nil
}
