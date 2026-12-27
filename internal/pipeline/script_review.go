package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/research"
)

// maxFixes is how many times the editor may touch one script. What is left waits for a person.
const maxFixes = 2

// scriptFix keeps both versions of a changed part, so the author sees what the editor did.
type scriptFix struct {
	Round  int    `json:"round"`
	Scene  string `json:"scene"`
	Code   string `json:"code"`
	Why    string `json:"why"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// ScriptReview is the report of the editor stored next to a script.
type ScriptReview struct {
	Brief    string              `json:"brief,omitempty"` // the one-off direction of the order
	Reason   string              `json:"reason,omitempty"`
	Others   []string            `json:"others,omitempty"` // ideas that were not chosen
	Problems []editorial.Problem `json:"problems"`
	Fixes    []scriptFix         `json:"fixes"`
	Critic   string              `json:"critic"` // the model that read the text, empty when nobody did
	Note     string              `json:"note,omitempty"`
	Calls    int                 `json:"calls"`
}

// ReadReview opens the report of a script.
func ReadReview(t *db.ScriptText) ScriptReview {
	var r ScriptReview
	if t != nil {
		_ = json.Unmarshal([]byte(t.Review), &r)
	}
	if r.Problems == nil {
		r.Problems = []editorial.Problem{}
	}
	if r.Fixes == nil {
		r.Fixes = []scriptFix{}
	}
	return r
}

func serious(list []editorial.Problem) []editorial.Problem {
	return slices.DeleteFunc(slices.Clone(list), func(p editorial.Problem) bool { return p.Level == editorial.Remark })
}

// edit checks a script by the rules, then lets a local critic read it. Marked parts are fixed at most
// twice; a fix that breaks a rule is thrown away and the text stays as it was.
func (d *draft) edit(ctx context.Context, sb topicStoryboard) (topicStoryboard, ScriptReview, error) {
	r := ScriptReview{Brief: d.w.order.Angle, Reason: d.idea.Reason, Fixes: []scriptFix{}}
	for _, c := range d.w.ideas {
		r.Others = append(r.Others, c.Title)
	}
	rules := d.w.rules(d.genre, d.plan.cta.Applied)
	if d.w.e.script != nil {
		d.w.e.script.set(ScriptReviewing)
	}
	for round := 1; ; round++ {
		r.Problems, r.Critic = editorial.Check(sb.script(), rules), ""
		if len(serious(r.Problems)) == 0 {
			found, model, err := d.criticise(ctx, sb)
			if ctx.Err() != nil {
				return sb, r, ctx.Err()
			}
			r.Problems, r.Critic = append(r.Problems, found...), model
			if err != nil {
				r.Note = "Критик не прочитав текст: " + criticFailure(err)
				break
			}
		}
		open := serious(r.Problems)
		if len(open) == 0 || round > maxFixes {
			break
		}
		fixed, log, err := d.fix(ctx, sb, open, round)
		if ctx.Err() != nil {
			return sb, r, ctx.Err()
		}
		if err != nil {
			r.Note = "Виправлення не вдалося, текст лишився без змін"
			if errors.Is(err, llm.ErrAttempts) {
				r.Note = "Вичерпано ліміт запитів на цей сценарій"
			}
			break
		}
		sb, r.Fixes = fixed, append(r.Fixes, log...)
	}
	if r.Problems == nil {
		r.Problems = []editorial.Problem{}
	}
	r.Calls = d.calls.Used()
	return sb, r, nil
}

var errNoCritic = errors.New("локальну модель не налаштовано")

func criticFailure(err error) string {
	switch {
	case errors.Is(err, errNoCritic):
		return err.Error()
	case errors.Is(err, llm.ErrAttempts):
		return "вичерпано ліміт запитів на цей сценарій"
	}
	return "локальна модель не відповіла як слід"
}

// criticCodes are the only things the critic may judge. Facts and numbers belong to the rules.
var criticCodes = []string{"vague_hook", "weak_transition", "no_value", "unnatural", "contradiction", "no_answer"}

func (d *draft) criticise(ctx context.Context, sb topicStoryboard) ([]editorial.Problem, string, error) {
	if !d.w.e.LLM.HasLocal() {
		return nil, "", errNoCritic
	}
	var model string
	parts := sb.parts()
	req, err := d.request("story_critic", &model, map[string]string{"genre": d.genre.Brief(), "promise": sb.Promise, "answer": sb.Answer, "script": sb.listing()},
		"brand_name", "niche", "persona_prompt", "style", "angle_brief", "client_brief", "fact_source")
	if err != nil {
		return nil, "", err
	}
	req.MaxSelfCorrections = 1
	type report struct {
		Problems []editorial.Problem `json:"problems"`
	}
	out, _, err := llm.CompleteJSON(llm.WithRoute(ctx, llm.OnlyLocal), d.w.e.LLM, req, func(r report) (report, error) {
		for i := range r.Problems {
			p := &r.Problems[i]
			p.By, p.Why, p.Fix = "critic", strings.TrimSpace(p.Why), strings.TrimSpace(p.Fix)
			if !slices.Contains(criticCodes, p.Code) {
				return r, fmt.Errorf("невідомий код проблеми %q", p.Code)
			}
			if _, ok := parts[p.Scene]; !ok {
				return r, fmt.Errorf("немає сцени %q", p.Scene)
			}
			if _, size := research.Overlap(p.Fix, ""); p.Why == "" || size < 2 {
				return r, fmt.Errorf("%s: потрібні пояснення і конкретна пропозиція", p.Scene)
			}
			if p.Level != editorial.Serious {
				p.Level = editorial.Remark
			}
		}
		r.Problems = r.Problems[:min(4, len(r.Problems))]
		return r, nil
	})
	if err != nil {
		return nil, "", err
	}
	if model == "" {
		model = "local"
	}
	return out.Problems, model, nil
}

type fixedPart struct {
	ID     string   `json:"id"`
	Text   string   `json:"text"`
	Facts  []string `json:"facts"`
	Stance string   `json:"stance"`
}

// fix rewrites only the marked parts. Any other part in the answer is refused.
func (d *draft) fix(ctx context.Context, sb topicStoryboard, open []editorial.Problem, round int) (topicStoryboard, []scriptFix, error) {
	parts := sb.parts()
	first, order := map[string]editorial.Problem{}, []string{}
	var task strings.Builder
	for _, p := range open {
		text, ok := parts[p.Scene]
		if !ok {
			continue // the whole story or its title: only a person can decide
		}
		if _, known := first[p.Scene]; !known {
			first[p.Scene] = p
			order = append(order, p.Scene)
		}
		n := len(spokenWords(text))
		fmt.Fprintf(&task, "- id %q, %d-%d words. Problem %q: %s Suggestion: %s\n", p.Scene, max(3, n-4), n+6, p.Code, p.Why, p.Fix)
	}
	if len(order) == 0 {
		return sb, nil, errors.New("проблему не можна виправити адресно")
	}
	req, err := d.request("story_fix", nil, map[string]string{"genre": d.genre.Brief(), "promise": sb.Promise, "answer": sb.Answer,
		"script": sb.listing(), "problems": task.String(), "cta_rule": d.plan.rule()}, "brand_name", "niche", "style", "topic", "angle_brief", "client_brief")
	if err != nil {
		return sb, nil, err
	}
	rules := d.w.rules(d.genre, d.plan.cta.Applied)
	type answer struct {
		Parts []fixedPart `json:"parts"`
	}
	fixed := sb
	_, _, err = llm.CompleteJSON(llm.WithRoute(ctx, d.w.studio.ScriptEngine), d.w.e.LLM, req, func(a answer) (answer, error) {
		next := sb
		next.Scenes = slices.Clone(sb.Scenes)
		done := map[string]bool{}
		for _, p := range a.Parts {
			if _, ok := first[p.ID]; !ok || done[p.ID] {
				return a, fmt.Errorf("частину %q не просили змінювати", p.ID)
			}
			if done[p.ID] = true; strings.TrimSpace(p.Text) == "" {
				return a, fmt.Errorf("частина %q порожня", p.ID)
			}
			next.put(p)
		}
		if len(done) != len(order) {
			return a, fmt.Errorf("потрібні всі частини: %s", strings.Join(order, ", "))
		}
		if err := d.w.facts.mark(&next, d.w.t.Language); err != nil {
			return a, err
		}
		d.w.normalize(&next)
		next, err := d.accept(next)
		if err != nil {
			return a, err
		}
		for _, p := range editorial.Check(next.script(), rules) {
			if p.Level == editorial.Block && done[p.Scene] {
				return a, fmt.Errorf("%s: %s. %s", p.Scene, p.Why, p.Fix)
			}
		}
		fixed = next
		return a, nil
	})
	if err != nil {
		return sb, nil, err
	}
	var log []scriptFix
	now := fixed.parts()
	for _, id := range order {
		log = append(log, scriptFix{Round: round, Scene: id, Code: first[id].Code, Why: first[id].Why, Before: parts[id], After: now[id]})
	}
	return fixed, log, nil
}

// parts maps every text that can be fixed alone to its ID.
func (s topicStoryboard) parts() map[string]string {
	out := map[string]string{editorial.OfHook: s.HookText, editorial.OfCaption: s.CaptionText}
	for _, sc := range s.Scenes {
		out[sc.ID] = sc.Narration
	}
	return out
}

func (s *topicStoryboard) put(p fixedPart) {
	switch p.ID {
	case editorial.OfHook:
		s.HookText = strings.TrimSpace(p.Text)
	case editorial.OfCaption:
		s.CaptionText = strings.TrimSpace(p.Text)
	default:
		i := slices.IndexFunc(s.Scenes, func(sc storyScene) bool { return sc.ID == p.ID })
		sc := &s.Scenes[i]
		sc.Narration, sc.Facts = strings.TrimSpace(p.Text), slices.Clone(p.Facts)
		if p.Stance != "" {
			sc.Stance = p.Stance
		}
		// An accent on a word that is gone would mark nothing.
		sc.Keywords = slices.DeleteFunc(slices.Clone(sc.Keywords), func(k string) bool {
			return !strings.Contains(strings.ToLower(sc.Narration), strings.ToLower(k))
		})
	}
}

// listing shows a script to the critic and to the editor.
func (s topicStoryboard) listing() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[%s] %s\n", editorial.OfHook, s.HookText)
	for _, sc := range s.Scenes {
		fmt.Fprintf(&b, "[%s] (%s, %s", sc.ID, sc.Role, sc.Stance)
		if len(sc.Facts) > 0 {
			b.WriteString(", facts " + strings.Join(sc.Facts, " "))
		}
		b.WriteString(") " + sc.Narration + "\n")
	}
	fmt.Fprintf(&b, "[%s] %s", editorial.OfCaption, s.CaptionText)
	return b.String()
}
