package pipeline

import (
	"context"
	"encoding/json"

	"farms/internal/db"
	"farms/internal/verdict"
)

// ReviewRow is one check of a video next to the one before it.
type ReviewRow struct {
	ID       int64    `json:"id"`
	State    string   `json:"state"`
	Score    int      `json:"score"`
	Checked  int      `json:"checked"`
	Approval string   `json:"approval"`
	At       string   `json:"at"`
	NewFile  bool     `json:"new_file"` // another file than in the check before
	NewText  bool     `json:"new_text"`
	Gone     []string `json:"gone"` // the reasons this version has solved
	Added    []string `json:"added"`
}

// ReviewView is everything the owner needs to decide about a finished video.
type ReviewView struct {
	Decision *FinalReport  `json:"decision"` // nil when nobody has compared the file with its plan
	ID       int64         `json:"id"`
	At       string        `json:"at"`
	Approval string        `json:"approval"`
	Stale    string        `json:"stale"`    // why the decision is about another version, empty when it is not
	History  []ReviewRow   `json:"history"`  // the newest first
	Repairs  []db.QCRepair `json:"repairs"`  // automatic attempts of this script
	Left     int           `json:"left"`     // attempts that remain
	Usage    db.VideoUsage `json:"usage"`    // calls of this video
	Revision string        `json:"revision"` // empty when the file may not be checked again
	Story    bool          `json:"story"`    // the text is written by its genre and has a check of its content
	Scenes   int           `json:"scenes"`
}

// OpenReview reads the last check of a video and compares it with the video as it is now.
func OpenReview(ctx context.Context, s *db.Store, v db.VariantView) (ReviewView, error) {
	out := ReviewView{History: []ReviewRow{}, Repairs: repairsOf(v.Variant).Repairs, Revision: RemountRevision(v), Story: newRoute(v.Variant)}
	if out.Repairs == nil {
		out.Repairs = []db.QCRepair{}
	}
	out.Left = max(0, db.MaxQCRepairs-len(out.Repairs))
	var story topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &story) == nil {
		out.Scenes = len(story.Scenes)
	}
	var err error
	if out.Usage, err = s.VideoUsage(ctx, v.ID); err != nil {
		return out, err
	}
	list, err := s.VideoDecisions(ctx, v.ID)
	if err != nil || len(list) == 0 {
		return out, err
	}
	reports := make([]FinalReport, len(list))
	for i, d := range list {
		if err := json.Unmarshal(d.Report, &reports[i]); err != nil {
			return out, err
		}
	}
	for i, d := range list {
		row := ReviewRow{ID: d.ID, State: d.State, Score: d.Score, Checked: d.Checked, Approval: d.Approval, At: d.CreatedAt, Gone: []string{}, Added: []string{}}
		if i+1 < len(list) {
			before := list[i+1]
			row.NewFile, row.NewText = d.Video != before.Video, d.Script != before.Script
			row.Gone, row.Added = missing(reports[i+1], reports[i]), missing(reports[i], reports[i+1])
		}
		out.History = append(out.History, row)
	}
	last := list[0]
	out.Decision, out.ID, out.At, out.Approval = &reports[0], last.ID, last.CreatedAt, last.Approval
	script, evidence, err := s.VideoTexts(ctx, v.ID)
	if err != nil {
		return out, err
	}
	switch {
	case script != last.Script:
		out.Stale = "Текст змінився після перевірки"
	case evidence != last.Evidence:
		out.Stale = "Джерела оновилися після перевірки"
	case last.Rules != verdict.Version:
		out.Stale = "Правила перевірки оновилися"
	case v.VideoPath == nil || db.FileSHA256(*v.VideoPath) != last.Video:
		out.Stale = "Файл змінився після перевірки"
	}
	return out, nil
}

// missing lists the serious and unknown reasons of one check that the other does not have.
func missing(from, in FinalReport) []string {
	known := map[string]bool{}
	for _, f := range in.Findings {
		known[f.Key()] = true
	}
	out := []string{}
	for _, f := range from.Findings {
		if f.Level != verdict.Note && !known[f.Key()] {
			out = append(out, f.Why)
		}
	}
	return out
}
