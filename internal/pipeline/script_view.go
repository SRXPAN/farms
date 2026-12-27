package pipeline

import (
	"context"
	"encoding/json"
	"errors"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/monetize"
	"farms/internal/research"
	"farms/internal/staging"
)

// TextScene is the editorial side of one scene as its author sees it.
type TextScene struct {
	ID     string   `json:"id"`
	Role   string   `json:"role"`
	Stance string   `json:"stance"`
	Facts  []string `json:"facts"`
	Visual string   `json:"visual"`
	Link   string   `json:"link"`
	Sec    float64  `json:"sec"`
	// Pick is the shot of the scene and the reason for it, nil until footage was looked for.
	Pick *scenePick `json:"pick,omitempty"`
	// Show is how the scene is made, nil before the plan of the show existed.
	Show *staging.Show `json:"show,omitempty"`
}

// TextFact is one checked statement a scene may rest on.
type TextFact struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// StoryText is everything the studio shows about a script written before its footage.
type StoryText struct {
	Genre    string          `json:"genre"`
	Title    string          `json:"genre_title"`
	Promise  string          `json:"promise"`
	Answer   string          `json:"answer"`
	Approved bool            `json:"approved"`
	TextOnly bool            `json:"text_only"`
	Restore  bool            `json:"can_restore"`
	Blocked  bool            `json:"blocked"`
	Scenes   []TextScene     `json:"scenes"`
	Facts    []TextFact      `json:"facts"`
	Review   ScriptReview    `json:"review"`
	Budget   monetize.Preset `json:"-"`
	Led      bool            `json:"by_content"`
	Sec      int             `json:"target_sec"`
}

// ReadStoryText returns nil for a script of the old route.
func ReadStoryText(ctx context.Context, s *db.Store, v db.VariantView) (*StoryText, error) {
	var sb topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &sb) != nil || sb.Genre == "" {
		return nil, nil
	}
	g, ok := editorial.Find(sb.Genre)
	if !ok {
		return nil, nil
	}
	state, err := s.ScriptText(ctx, v.ID)
	if err != nil || state == nil {
		return nil, err
	}
	report, _, err := videoEvidence(ctx, s, v.ID)
	if err != nil {
		return nil, err
	}
	out := StoryText{Genre: g.ID, Title: g.Title, Promise: sb.Promise, Answer: sb.Answer, Approved: state.Approved, TextOnly: sb.textOnly(),
		Restore: state.Previous != "" && v.StoryboardHold, Review: ReadReview(state), Budget: sb.budget(v.DurationPreset), Facts: []TextFact{}}
	out.Led, out.Sec = sb.Length != nil && sb.Length.ContentLed, out.Budget.TargetSec
	for _, p := range out.Review.Problems {
		out.Blocked = out.Blocked || p.Level == editorial.Block
	}
	for _, sc := range sb.Scenes {
		out.Scenes = append(out.Scenes, TextScene{ID: sc.ID, Role: g.RoleTitle(sc.Role), Stance: sc.Stance, Facts: append([]string{}, sc.Facts...), Visual: sc.Visual, Link: sc.Link, Sec: sc.Sec, Pick: sc.Pick, Show: sc.Show})
	}
	if report != nil {
		for _, f := range report.Usable() {
			out.Facts = append(out.Facts, TextFact{f.ID, f.Text})
		}
	}
	return &out, nil
}

// CheckOrder refuses at once an order that can never be written, before a job starts. An empty topicID
// means a topic nobody has added yet.
func CheckOrder(ctx context.Context, s *db.Store, topicID string, o StoryOrder) error {
	if o.Genre == "" {
		if o.Preset == editorial.ByContent {
			return errors.New("довжина «За змістом» потребує жанру")
		}
		return nil
	}
	if !editorial.Valid(o.Genre) {
		return errors.New("невідомий жанр")
	}
	g, chosen := editorial.Find(o.Genre)
	if !chosen {
		return nil
	}
	if topicID == "" {
		return g.Fits("")
	}
	state, err := s.ResearchState(ctx, topicID)
	if err != nil || state.Revision == 0 {
		return errors.Join(err, g.Fits(""))
	}
	var set research.Settings
	if err := json.Unmarshal([]byte(state.Settings), &set); err != nil {
		return errors.New("не вдалося прочитати параметри дослідження")
	}
	return g.Fits(set.Kind) // «auto» is decided by the research itself
}

// TextFirst reports a script that is waiting for its footage.
func (p RenderPlan) TextFirst() bool { return p.text != nil && len(p.ids) == 0 }
