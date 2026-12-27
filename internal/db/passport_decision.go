package db

import (
	"context"
	"encoding/json"

	"farms/internal/verdict"
)

// PassportDecision is the check of the finished file in the package: who let the video out and what was known then.
// The reasons are codes with their scene and time. Their full wording stays on the farm.
type PassportDecision struct {
	Video     string            `json:"video_sha256"`
	Script    string            `json:"script_sha256"`
	Evidence  string            `json:"evidence_sha256,omitempty"`
	Rules     string            `json:"rules"`
	State     string            `json:"state"`
	Score     int               `json:"score"`
	Checked   int               `json:"checked"`
	Approval  string            `json:"approval,omitempty"`
	CheckedAt string            `json:"checked_at"`
	Critic    string            `json:"critic,omitempty"`
	Fixes     int               `json:"fixes"`
	Marks     []verdict.Mark    `json:"marks"`
	Reasons   []PassportFinding `json:"reasons"`
}

// PassportFinding is one reason without free text.
type PassportFinding struct {
	Code      string `json:"code"`
	Criterion string `json:"criterion"`
	Level     string `json:"level"`
	Scene     int    `json:"scene,omitempty"`
	At        int64  `json:"at_ms"`
}

func (s *Store) passportDecision(ctx context.Context, variantID string) (*PassportDecision, error) {
	d, err := s.VideoDecision(ctx, variantID)
	if err != nil || d == nil {
		return nil, err
	}
	var r struct {
		Critic   string            `json:"critic"`
		Fixes    int               `json:"fixes"`
		Marks    []verdict.Mark    `json:"marks"`
		Findings []PassportFinding `json:"findings"`
	}
	if err := json.Unmarshal(d.Report, &r); err != nil {
		return nil, err
	}
	if r.Marks == nil {
		r.Marks = []verdict.Mark{}
	}
	if r.Findings == nil {
		r.Findings = []PassportFinding{}
	}
	return &PassportDecision{Video: d.Video, Script: d.Script, Evidence: d.Evidence, Rules: d.Rules, State: d.State, Score: d.Score, Checked: d.Checked,
		Approval: d.Approval, CheckedAt: d.CreatedAt, Critic: r.Critic, Fixes: r.Fixes, Marks: r.Marks, Reasons: r.Findings}, nil
}
