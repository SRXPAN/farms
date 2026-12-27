package pipeline

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"

	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/monetize"
	"farms/internal/rights"
)

// FootageSource is one donor video, archive page or uploaded file whose rights are not settled.
type FootageSource struct {
	ShotID string        `json:"shot_id"` // any of its shots, to confirm the rights
	Title  string        `json:"title"`
	URL    string        `json:"source_url"`
	Shots  int           `json:"shots"`
	Sec    float64       `json:"sec"`
	Rights rights.Permit `json:"rights"`
}

// SceneCover is one scene of the newest text of a topic.
type SceneCover struct {
	By    string  `json:"by,omitempty"` // «stage» marks a scene the farm draws itself
	Scene int     `json:"scene"`
	State string  `json:"state"`
	Sec   float64 `json:"sec"`
	Have  float64 `json:"have_sec"`
	Text  string  `json:"text"`
}

// FootageReport answers whether a topic has enough footage for its next video.
type FootageReport struct {
	direction.Stock
	Shots     int             `json:"shots"`
	Blocked   []FootageSource `json:"rights"` // clean shots nobody may use automatically
	VariantID string          `json:"variant_id,omitempty"`
	Scenes    []SceneCover    `json:"scenes"`
}

// ReadFootage counts every file once. Shots with unsettled rights are listed apart: they are not material.
func ReadFootage(ctx context.Context, s *db.Store, root string, t db.Topic) (FootageReport, error) {
	out := FootageReport{Blocked: []FootageSource{}, Scenes: []SceneCover{}}
	sb := topicStoryboard{TopicID: t.ID, Scenes: []storyScene{{}}}
	c, err := newCasting(ctx, &Engine{Root: root, Store: s}, "", t.BrandID, &sb)
	if err != nil {
		return out, err
	}
	var clean, fresh float64
	blocked := map[string]*FootageSource{}
	for _, sh := range c.pool {
		sec, facts := float64(sh.DurationMs)/1000, c.facts(sh)
		if facts.Rights != "" {
			src := blocked[sh.RightsKey()]
			if src == nil {
				src = &FootageSource{ShotID: sh.ID, Title: shotTitle(sh), URL: sh.SourceURL, Rights: sh.Permit(c.grants)}
				blocked[sh.RightsKey()] = src
			}
			src.Shots, src.Sec = src.Shots+1, math.Round((src.Sec+sec)*10)/10
			continue
		}
		if direction.Unsafe(facts) != "" {
			continue
		}
		out.Shots, clean = out.Shots+1, clean+sec
		if sh.UsageCount == 0 {
			fresh += sec
		}
	}
	for _, src := range blocked {
		out.Blocked = append(out.Blocked, *src)
	}
	slices.SortFunc(out.Blocked, func(a, b FootageSource) int {
		return cmp.Or(cmp.Compare(b.Sec, a.Sec), cmp.Compare(a.ShotID, b.ShotID))
	})
	policy, err := s.PolicyFor(ctx, t.BrandID, t.ID)
	if err != nil {
		return out, err
	}
	target := float64(monetize.PresetFor(policy.Preset).TargetSec)
	id, script, err := s.NewestStory(ctx, t.ID)
	if err != nil {
		return out, err
	}
	var story topicStoryboard
	if id != "" && json.Unmarshal([]byte(script), &story) == nil {
		out.VariantID, target = id, 0
		for i, sc := range story.Scenes {
			cover := SceneCover{Scene: i + 1, Sec: sc.Sec, Text: sc.Narration}
			if sc.Show.NeedsShot() {
				target += sc.Sec
			}
			if sc.Pick != nil {
				cover.State, cover.Have, cover.By = sc.Pick.State, sc.Pick.Have, sc.Pick.By
			}
			out.Scenes = append(out.Scenes, cover)
		}
	}
	out.Stock = direction.Count(target, clean, fresh)
	return out, nil
}
