package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
)

// footageGap is a video that cannot be finished without its author. It is not a failure of a tool.
type footageGap struct{ reason string }

func (g footageGap) Error() string { return g.reason }

// waits explains in one line what the scenes still need. An empty answer means the video may be rendered.
func (s topicStoryboard) waits() string {
	var out []string
	for _, k := range []struct{ state, text string }{
		{sceneMissing, "немає придатного кадру для сцен %s: потрібна візуалізація або ваш вибір"},
		{sceneShort, "бракує матеріалу для сцен %s"},
		{sceneReview, "перегляньте кадри сцен %s"},
	} {
		var list []string
		for i, sc := range s.Scenes {
			if sc.Pick != nil && sc.Pick.State == k.state {
				list = append(list, fmt.Sprint(i+1))
			}
		}
		if len(list) > 0 {
			out = append(out, fmt.Sprintf(k.text, strings.Join(list, ", ")))
		}
	}
	return strings.Join(out, "; ")
}

// takePicks fills the plain list of shots the rest of the farm reads. A text with an open scene has none. A
// drawn scene keeps its place in the list empty: there is no shot, and nothing pretends to be one.
func (s *topicStoryboard) takePicks() (complete bool) {
	s.ShotIDs = nil
	ids := make([]string, len(s.Scenes))
	for i, sc := range s.Scenes {
		if !sc.Show.NeedsShot() {
			s.Scenes[i].Pick = sc.drawn()
			continue
		}
		if sc.Pick == nil || sc.Pick.Shot == "" || sc.Pick.State == sceneMissing || sc.Pick.State == sceneShort {
			return false
		}
		ids[i] = sc.Pick.Shot
	}
	s.ShotIDs = ids
	return true
}

// confirmPicks is the approval of a person who has seen the shots.
func (s *topicStoryboard) confirmPicks() {
	for i := range s.Scenes {
		if p := s.Scenes[i].Pick; p != nil && p.State == sceneReview {
			seen := *p
			seen.State, seen.Confirmed = sceneOK, true
			s.Scenes[i].Pick = &seen
		}
	}
}

// fitToVoice compares the shots with the real length of every scene. Only a shortage or a lost shot starts
// the match again, so a second render keeps the montage.
func (e *Engine) fitToVoice(ctx context.Context, v db.Variant, sb *topicStoryboard, spans []span, banned map[string]bool) ([]segment, []string, error) {
	if len(spans) != len(sb.Scenes) {
		return nil, nil, fmt.Errorf("озвучка має %d сцен замість %d", len(spans), len(sb.Scenes))
	}
	before, err := json.Marshal(sb)
	if err != nil {
		return nil, nil, err
	}
	for i, sp := range spans {
		sb.Scenes[i].Sec = float64(sp.EndMs-sp.StartMs) / 1000
	}
	c := &casting{e: e, sb: sb, variant: v.ID, brand: v.BrandID, banned: banned, rounds: 1, keep: func(*scenePick) bool { return true }}
	if err := c.load(ctx); err != nil {
		return nil, nil, err
	}
	if own := sb.Genre == editorial.Own; own && !c.enough() {
		_, who, hosted := e.hostOf(ctx, v.BrandID)
		if why := c.tellOwn(hosted && drawable(who)); why != "" {
			return nil, nil, footageGap{why}
		}
	} else if !own && !c.enough() {
		mains := make([]string, len(sb.Scenes))
		for i, sc := range sb.Scenes {
			mains[i] = sc.Pick.Shot
		}
		if err := c.run(ctx); err != nil {
			return nil, nil, err
		}
		for i, sc := range sb.Scenes {
			if sc.Pick.Shot != mains[i] && sc.Pick.State != sceneMissing {
				sc.Pick.State = sceneReview // the approved shot is gone, so the new one is only a proposal
			}
		}
		sb.takePicks()
		if why := sb.waits(); why != "" {
			if c.note != "" {
				why += ". Пошук: " + c.note
			}
			return nil, nil, footageGap{why}
		}
	}
	if after, err := json.Marshal(sb); err != nil {
		return nil, nil, err
	} else if string(after) != string(before) {
		if err := e.Store.SaveScenePicks(ctx, v.ID, v.ScriptJSON, string(after)); err != nil {
			return nil, nil, err
		}
	}
	segs, used := c.segments(spans)
	return segs, used, nil
}

// enough reports whether every shot is still permitted and every scene has seconds for the voice.
func (c *casting) enough() bool {
	for i := range c.sb.Scenes {
		if !c.lasts(i) {
			return false
		}
	}
	return true
}

func (c *casting) lasts(i int) bool {
	sc := c.sb.Scenes[i]
	if !sc.Show.NeedsShot() {
		return true
	}
	if sc.Pick == nil || c.index(sc.Pick.Shot) < 0 {
		return false
	}
	sc.Pick.Spare = slices.DeleteFunc(slices.Clone(sc.Pick.Spare), func(id string) bool {
		j := c.index(id)
		return j < 0 || c.judge(i, j, true).State != "ok"
	})
	if c.judge(i, c.index(sc.Pick.Shot), true).State != "ok" {
		return false
	}
	var have int64
	for _, id := range append([]string{sc.Pick.Shot}, sc.Pick.Spare...) {
		have += c.pool[c.index(id)].DurationMs
	}
	return float64(have+minSegmentMs) >= sc.Sec*1000
}

// segments cuts every scene from its own shots. Nothing is looped to hide a shortage: only the last frames
// of a scene, shorter than a readable cut, may repeat.
func (c *casting) segments(spans []span) (segs []segment, used []string) {
	for i, sp := range spans {
		p, show := c.sb.Scenes[i].Pick, c.sb.Scenes[i].Show
		if !show.NeedsShot() {
			segs = append(segs, segment{Scene: i + 1, DurationMs: sp.EndMs - sp.StartMs, Label: p.Label, Show: show})
			continue
		}
		ids := append([]string{p.Shot}, p.Spare...)
		remaining := sp.EndMs - sp.StartMs
		for k, id := range ids {
			sh := c.pool[c.index(id)]
			chunk := min(remaining, sh.DurationMs)
			if tail := remaining - chunk; tail > 0 && tail < minSegmentMs {
				if last := k == len(ids)-1; last || chunk < 2*minSegmentMs {
					chunk = remaining
				} else {
					chunk -= minSegmentMs - tail
				}
			}
			segs = append(segs, segment{Scene: i + 1, SourceMs: sh.DurationMs, ShotID: sh.ID, ShotPath: sh.FilePath, DurationMs: chunk, Label: p.Label, Year: p.Year, Show: show})
			used = append(used, sh.ID)
			if remaining -= chunk; remaining <= 0 {
				break
			}
		}
	}
	return segs, used
}

// replacePicked answers a defect found by the quality check. Only the spare shots of the same scene are
// taken: they passed the same rules. The choice of a person is never replaced.
func replacePicked(sb *topicStoryboard, cuts []renderCut, at []float64, banned map[string]bool) (bad []string) {
	for _, sec := range at {
		cut, ok := cutAt(cuts, int64(sec*1000))
		if !ok || cut.Scene < 1 || cut.Scene > len(sb.Scenes) || cut.Shot == "" || slices.Contains(bad, cut.Shot) {
			continue
		}
		p := *sb.Scenes[cut.Scene-1].Pick
		p.Spare = slices.DeleteFunc(slices.Clone(p.Spare), func(id string) bool { return id == cut.Shot || banned[id] })
		if cut.Shot == p.Shot {
			if p.By == byAuthor || len(p.Spare) == 0 {
				continue
			}
			p.Shot, p.Spare = p.Spare[0], p.Spare[1:]
			p.By, p.Score, p.Reason, p.Confirmed = byRepair, nil, "заміна після перевірки якості", false
			sb.ShotIDs[cut.Scene-1] = p.Shot
		}
		sb.Scenes[cut.Scene-1].Pick = &p
		bad = append(bad, cut.Shot)
	}
	return bad
}
