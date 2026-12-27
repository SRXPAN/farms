package pipeline

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/research"
	"farms/internal/verdict"
)

// finalCodes are the only things the reviewer of a finished video may judge. It never sees pictures or rights, and
// its remark alone never stops a video.
var finalCodes = []string{"vague_hook", "false_title", "weak_transition", "contradiction", "unsupported", "no_value", "unnatural", "no_answer"}

type finalRemark struct {
	Code  string `json:"code"`
	Scene int    `json:"scene"`
	Why   string `json:"why"`
	Fix   string `json:"fix"`
	Level string `json:"level"`
}

// film is the script with the times of the finished montage: what a viewer hears, scene by scene.
func (in *finalInput) film() string {
	var b strings.Builder
	for i, sc := range in.sb.Scenes {
		fmt.Fprintf(&b, "[%d] %.1f-%.1f s (%s, %s) %s\n", i+1, float64(in.starts[i+1])/1000, float64(in.ends[i+1])/1000, sc.Role, sc.Stance, sc.said())
	}
	return b.String()
}

// reviewFilm asks a local model that has not written the text. The answer to the same film comes from the cache.
func (e *Engine) reviewFilm(ctx context.Context, in *finalInput) ([]verdict.Finding, string, error) {
	if e.LLM == nil || !e.LLM.HasLocal() {
		return nil, "", errNoCritic
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "final_critic")
	if err != nil {
		return nil, "", err
	}
	facts, note := "none", "nothing was checked, so do not use the code \"unsupported\""
	if r := in.rules.Report; r != nil {
		facts, note = r.Prompt(), "the checked evidence for this topic"
		if r.Kind == "fiction" {
			note = "this is an invented story, its own world is no error"
		}
	}
	model := ""
	req := llm.GenerateRequest{Brands: []string{in.v.BrandID}, VariantID: in.v.ID, SourceID: db.TopicSourceID(in.sb.TopicID), ModelUsed: &model, Prompt: prompt, MaxSelfCorrections: 1,
		Vars: map[string]string{"language": in.v.Language, "topic": in.rules.Given[0], "title": in.sb.AngleTitle, "hook": in.sb.HookText, "promise": in.sb.Promise,
			"answer": in.sb.Answer, "genre": in.rules.Genre.Brief(), "context_note": note, "fresh_context": facts, "film": in.film()}}
	type report struct {
		Problems []finalRemark `json:"problems"`
	}
	out, _, err := llm.CompleteJSON(llm.WithRoute(ctx, llm.OnlyLocal), e.LLM, req, func(r report) (report, error) {
		for _, p := range r.Problems {
			if !slices.Contains(finalCodes, p.Code) {
				return r, fmt.Errorf("невідомий код проблеми %q", p.Code)
			}
			if p.Scene < 1 || p.Scene > len(in.sb.Scenes) {
				return r, fmt.Errorf("немає сцени %d", p.Scene)
			}
			if _, size := research.Overlap(p.Fix, ""); strings.TrimSpace(p.Why) == "" || size < 2 {
				return r, fmt.Errorf("сцена %d: потрібні пояснення і конкретна пропозиція", p.Scene)
			}
		}
		r.Problems = r.Problems[:min(4, len(r.Problems))]
		return r, nil
	})
	if err != nil {
		return nil, "", err
	}
	var found []verdict.Finding
	for _, p := range out.Problems {
		level := verdict.Note
		if p.Level == editorial.Serious && p.Code != "unnatural" {
			level = verdict.Must
		}
		if p.Code == "unsupported" && in.rules.Report == nil {
			continue
		}
		f := finding(level, ruleCriteria[p.Code], p.Code, p.Scene, in.starts[p.Scene], strings.TrimSpace(p.Why), strings.TrimSpace(p.Fix))
		f.By = "critic"
		found = append(found, f)
	}
	if model == "" {
		model = "local"
	}
	return found, model, nil
}

// noReview is a check that did not happen. It is never read as a good answer.
func noReview(err error) verdict.Finding {
	why := "локальна модель не відповіла як слід"
	if errors.Is(err, errNoCritic) {
		why = err.Error()
	}
	return finding(verdict.Unknown, verdict.Logic, "no_critic", 0, 0, "Зміст готового ролика не прочитано: "+why, "Увімкни локальну модель і перевір ролик ще раз, або переглянь його самостійно")
}
