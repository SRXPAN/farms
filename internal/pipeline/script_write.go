package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/research"
)

const (
	// maxScriptCalls is shared by the idea, the text, the critic and the fixes of one script.
	maxScriptCalls = 10
	// spareIdeas are asked on top of the ordered videos, so the choice is real.
	spareIdeas = 2
)

// storyWriter keeps what the videos of one order share: the evidence and the ideas nobody has told yet.
type storyWriter struct {
	e       *Engine
	t       db.Topic
	brand   db.Brand
	studio  db.StudioBrand
	order   StoryOrder
	facts   grounds
	meaning *angleVectors
	genres  []editorial.Genre
	ideas   []editorial.Concept
	jobs    []string // calls of the ideas, booked on the first video
}

// newStoryWriter refuses an order that cannot be written before any request to a model.
func (e *Engine) newStoryWriter(ctx context.Context, topicID string, order StoryOrder) (*storyWriter, error) {
	w := &storyWriter{e: e, order: order}
	var err error
	if w.t, err = e.Store.GetTopic(ctx, topicID); err != nil {
		return nil, err
	}
	if w.brand, err = e.Store.GetBrandByID(ctx, w.t.BrandID); err != nil {
		return nil, err
	}
	if !strings.EqualFold(w.brand.Language, w.t.Language) {
		return nil, errors.New("мова теми не збігається з мовою бренду")
	}
	if err = e.checkLanguage(w.t.Language, w.brand.VoiceID, true); err != nil {
		return nil, err
	}
	if err = CheckStyle(ctx, e.Store, e.Root, w.t.BrandID, order); err != nil {
		return nil, err
	}
	if w.studio, err = e.Store.GetStudioBrand(ctx, w.t.BrandID); err != nil {
		return nil, err
	}
	if w.facts, err = e.evidence(ctx, w.t, order.Angle); err != nil {
		return nil, err
	}
	if w.genres, err = editorial.Allowed(order.Genre, w.facts.kind(), w.studio.TonePreset); err != nil {
		return nil, err
	}
	w.meaning = e.newAngleVectors(w.t)
	return w, nil
}

func (g grounds) kind() string {
	if g.snapshot == nil {
		return ""
	}
	return g.report.Kind
}

// count is -1 without research, and also for an invented story: its length is not a matter of evidence.
func (g grounds) count() int {
	if g.snapshot == nil || g.fiction() {
		return -1
	}
	return len(g.report.Usable())
}

// key finds the same order again after a restart or a failed search for footage.
func (o StoryOrder) key(topicID string) string {
	parts := []string{topicID, o.Genre, o.Preset, sanitizeBriefText(o.Angle)}
	if o.Style != "" { // another show is another order; the keys of the older ones stay
		parts = append(parts, o.Style)
	}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return fmt.Sprintf("%x", sum[:16])
}

func (w *storyWriter) measure(preset string, g editorial.Genre) (editorial.Length, string, error) {
	return editorial.Measure(preset, w.t.Language, w.studio.VoiceRatePct, w.facts.count(), g)
}

// write makes one script without footage and saves it held. It returns the ID and whether the editor
// left something for the author.
func (w *storyWriter) write(ctx context.Context) (id string, open bool, warnings []string, err error) {
	e := w.e
	if err := e.checkSpace(ctx); err != nil {
		return "", false, nil, err
	}
	preset := w.order.Preset
	var plan orderPlan
	if preset != editorial.ByContent {
		if plan, err = e.planOrder(ctx, w.brand, w.t, w.order); err != nil {
			return "", false, nil, err
		}
		preset = plan.Preset
		if _, _, err = w.measure(preset, w.genres[0]); err != nil {
			return "", false, nil, err
		}
	}
	calls := llm.NewAttempts(maxScriptCalls)
	ctx = llm.WithAttempts(ctx, calls)
	base, err := w.context(ctx, plan.campaign)
	if err != nil {
		return "", false, nil, err
	}
	idea, err := w.next(ctx, base)
	if err != nil {
		return "", false, nil, fmt.Errorf("задум: %w", err)
	}
	genre, _ := editorial.Find(idea.Genre)
	length, id70, err := w.measure(preset, genre)
	if err != nil {
		return "", false, nil, err
	}
	if w.order.Preset == editorial.ByContent {
		order := w.order
		order.Preset = id70
		if plan, err = e.planOrder(ctx, w.brand, w.t, order); err != nil {
			return "", false, nil, err
		}
		if plan.Preset != id70 { // the channel or the client accepts only this length
			if length, id70, err = w.measure(plan.Preset, genre); err != nil {
				return "", false, nil, err
			}
		}
	}
	if plan.warning != "" {
		warnings = append(warnings, plan.warning)
	}
	d := &draft{w: w, plan: plan, genre: genre, idea: idea, preset: length.Preset(id70), base: base, calls: calls}
	sb, err := d.text(ctx, length)
	if err != nil {
		return "", false, warnings, fmt.Errorf("сценарій: %w", err)
	}
	sb, review, err := d.edit(ctx, sb)
	if err != nil {
		return "", false, warnings, err
	}
	sb.plan(w.stage(ctx, genre, sb))
	raw, err := json.Marshal(sb)
	if err != nil {
		return "", false, warnings, err
	}
	note, err := json.Marshal(review)
	if err != nil {
		return "", false, warnings, err
	}
	open = len(serious(review.Problems)) > 0 || review.Critic == ""
	v, err := e.Store.CreateStoryboard(ctx, w.t, db.Storyboard{Research: w.facts.snapshot, CampaignID: plan.campaignID(), VoiceID: w.brand.VoiceID, Script: string(raw),
		Preset: id70, Route: plan.route, Hold: true, CTA: plan.cta, AngleTitle: sb.AngleTitle, HookSummary: sb.HookSummary,
		Text: &db.ScriptText{OrderKey: w.order.key(w.t.ID), Approved: !w.order.Hold && !open, Review: string(note)}}, e.now())
	if err != nil {
		return "", false, warnings, err
	}
	for _, job := range append(w.jobs, d.jobs...) {
		if err := e.Store.LinkUsage(ctx, job, v.ID); err != nil {
			warnings = append(warnings, "Не збережено вартість сценарію: "+err.Error())
		}
	}
	w.jobs = nil
	w.meaning.remember(ctx, v.ID)
	return v.ID, open, warnings, nil
}

// context holds the variables the prompts of one script share.
func (w *storyWriter) context(ctx context.Context, camp *db.Campaign) (map[string]string, error) {
	pool, err := w.e.Store.ListCleanTopicShots(ctx, w.t.ID)
	if err != nil {
		return nil, err
	}
	_, who, hosted := w.e.hostOf(ctx, w.t.BrandID)
	vars := map[string]string{
		"brand_name": w.brand.Name, "niche": w.brand.Niche, "persona_prompt": hostPersona(w.brand.PersonaPrompt, who, hosted),
		"style": styleInstructions(w.studio, false), "topic": w.t.Query, "language": w.t.Language,
		"angle_brief": w.order.briefVar(w.t.AngleBrief), "client_brief": clientBriefVars(camp)["client_brief"],
	}
	maps.Copy(vars, w.facts.vars(w.e.topicContext(ctx, w.t, w.facts, pool)))
	return vars, nil
}

func (w *storyWriter) rules(g editorial.Genre, sells bool) editorial.Rules {
	var report *research.Report
	if w.facts.snapshot != nil {
		report = &w.facts.report
	}
	return textRules(w.e.Root, w.t.Language, g, report, []string{w.t.Query, w.t.AngleBrief, w.order.Angle}, sells)
}

// next takes the best idea that is still new. One answer of the model serves the whole order.
func (w *storyWriter) next(ctx context.Context, base map[string]string) (editorial.Concept, error) {
	history, err := w.e.Store.StoryHistory(ctx, w.t.BrandID, w.t.ID)
	used := history.Angles
	if err != nil {
		return editorial.Concept{}, err
	}
	w.meaning.load(ctx, used)
	fresh := func(list []editorial.Concept) []editorial.Concept {
		list = editorial.Clean(list, w.genres, w.rules(w.genres[0], false))
		list = slices.DeleteFunc(list, func(c editorial.Concept) bool {
			return rejectedAngle(history, c.Title, c.Promise) || slices.ContainsFunc(used, func(a db.TopicAngle) bool { return duplicateInMode(w.studio.AngleStrictness, a, c.Title, c.Promise) })
		})
		return editorial.Rank(list, func(c editorial.Concept) float64 {
			near := 0.0
			for _, a := range used {
				near = max(near, angleLexicalScore(a, c.Title, c.Promise))
			}
			return near
		})
	}
	// pick asks the slow comparison by meaning only about the best ideas, one by one.
	pick := func(list []editorial.Concept) (editorial.Concept, error) {
		problem := errors.New("жодна ідея не має відповіді в матеріалах або всі повторюють використані")
		for i, c := range list {
			if err := w.meaning.check(ctx, w.studio.AngleStrictness, c.Title, c.Promise); err != nil {
				problem = err
				continue
			}
			w.ideas = slices.Delete(slices.Clone(list), i, i+1)
			return c, nil
		}
		return editorial.Concept{}, problem
	}
	if c, err := pick(fresh(w.ideas)); err == nil {
		return c, nil
	}
	feedback, err := w.e.Store.Feedback(ctx, w.t.BrandID)
	if err != nil {
		return editorial.Concept{}, err
	}
	prompt, err := llm.LoadPrompt(filepath.Join(w.e.Root, "config", "prompts"), "story_concepts")
	if err != nil {
		return editorial.Concept{}, err
	}
	menu := make([]string, len(w.genres))
	for i, g := range w.genres {
		menu[i] = g.Menu()
	}
	vars := maps.Clone(base)
	vars["count"], vars["genres"] = fmt.Sprint(max(1, w.order.Count)+spareIdeas), strings.Join(menu, "\n")
	vars["angle_rule"], vars["used_angles"] = memoryInstruction(w.studio.AngleStrictness), seriesMemory(history, feedback)
	type answer struct {
		Concepts []editorial.Concept `json:"concepts"`
	}
	var best editorial.Concept
	var job string
	_, _, err = llm.CompleteJSON(llm.WithRoute(ctx, w.studio.ScriptEngine), w.e.LLM, llm.GenerateRequest{Brands: []string{w.t.BrandID},
		SourceID: db.TopicSourceID(w.t.ID), Job: &job, Prompt: prompt, Vars: vars}, func(a answer) (answer, error) {
		var err error
		best, err = pick(fresh(a.Concepts))
		return a, err
	})
	w.jobs = append(w.jobs, job)
	return best, err
}

// draft is the work on one text.
type draft struct {
	w      *storyWriter
	plan   orderPlan
	genre  editorial.Genre
	idea   editorial.Concept
	preset monetize.Preset
	base   map[string]string
	calls  *llm.Attempts
	jobs   []string
}

func (d *draft) request(id string, model *string, more map[string]string, drop ...string) (llm.GenerateRequest, error) {
	prompt, err := llm.LoadPrompt(filepath.Join(d.w.e.Root, "config", "prompts"), id)
	vars := maps.Clone(d.base)
	maps.Copy(vars, more)
	for _, key := range drop {
		delete(vars, key)
	}
	d.jobs = append(d.jobs, "")
	return llm.GenerateRequest{Brands: []string{d.w.t.BrandID}, SourceID: db.TopicSourceID(d.w.t.ID), ModelUsed: model,
		Job: &d.jobs[len(d.jobs)-1], Prompt: prompt, Vars: vars}, err
}

// text writes the script of the chosen idea. The core owns the title, the promise and the scene IDs.
func (d *draft) text(ctx context.Context, length editorial.Length) (topicStoryboard, error) {
	idea, _ := json.Marshal(map[string]any{"title": d.idea.Title, "hook": d.idea.Hook, "promise": d.idea.Promise, "answer": d.idea.Answer, "facts": d.idea.Facts})
	var model string
	req, err := d.request("story_script", &model, map[string]string{"concept": string(idea), "genre": d.genre.Brief(), "cta_rule": d.plan.rule(),
		"min_words": fmt.Sprint(d.preset.MinWords), "max_words": fmt.Sprint(d.preset.MaxWords), "target_sec": fmt.Sprint(d.preset.TargetSec),
		"min_scenes": fmt.Sprint(d.preset.MinScenes), "max_scenes": fmt.Sprint(d.preset.MaxScenes)})
	if err != nil {
		return topicStoryboard{}, err
	}
	sb, _, err := llm.CompleteJSON(llm.WithRoute(ctx, d.w.studio.ScriptEngine), d.w.e.LLM, req, func(w written) (written, error) {
		s := w.topicStoryboard
		if model != "" {
			s.ScriptModel = model
		}
		s.TopicID, s.Genre, s.AngleTitle, s.HookSummary = d.w.t.ID, d.genre.ID, d.idea.Title, d.idea.Promise
		s.Promise, s.Answer, s.Length, s.ShotIDs = d.idea.Promise, d.idea.Answer, &length, nil
		s.CaptionText = d.plan.caption(s.CaptionText)
		if err := d.w.facts.mark(&s, d.w.t.Language); err != nil {
			return w, err
		}
		d.w.normalize(&s)
		s, err := d.accept(s)
		for _, p := range editorial.Check(s.script(), d.w.rules(d.genre, d.plan.cta.Applied)) {
			if err == nil && p.Code == "structure" { // a missing step is a new text, not a fix of one scene
				err = fmt.Errorf("%s: %s", p.Why, p.Fix)
			}
		}
		return written{s}, err
	})
	return sb.topicStoryboard, err
}

// accept holds the rules without which a text cannot be saved at all.
func (d *draft) accept(s topicStoryboard) (topicStoryboard, error) {
	if err := d.plan.check(append(s.narration(), s.HookText, s.CaptionText)...); err != nil {
		return s, err
	}
	s, err := d.w.e.validateText(s, d.w.t.Language, d.preset)
	s.timing()
	return s, err
}

func (w *storyWriter) stage(ctx context.Context, g editorial.Genre, sb topicStoryboard) stageSet {
	var report *research.Report
	if w.facts.snapshot != nil {
		report = &w.facts.report
	}
	return w.e.stageFor(ctx, w.t.BrandID, w.order.Style, g.ID, report, []string{w.t.Query, w.t.AngleBrief, w.order.Angle}, strings.Join(sb.narration(), " "))
}

// normalize gives the scenes their permanent IDs and drops links to facts that do not exist.
func (w *storyWriter) normalize(s *topicStoryboard) {
	known := map[string]bool{}
	for _, f := range w.facts.report.Usable() {
		known[f.ID] = true
	}
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		sc.ID, sc.Shot, sc.Pick, sc.Narration = fmt.Sprintf("s%d", i+1), 0, nil, strings.TrimSpace(sc.Narration)
		if sc.Show != nil {
			sc.Show.By = "" // only a person speaks for the author
		}
		if !slices.Contains(editorial.Stances, sc.Stance) {
			sc.Stance = editorial.Fact
		}
		sc.Facts = slices.DeleteFunc(sc.Facts, func(id string) bool { return !known[id] })
	}
}

// timing estimates how long every scene sounds.
func (s *topicStoryboard) timing() {
	if s.Length == nil {
		return
	}
	perWord := float64(s.Length.Sec) * 2 / float64(max(1, s.Length.Words[0]+s.Length.Words[1]))
	for i := range s.Scenes {
		s.Scenes[i].Sec = math.Round(float64(len(spokenWords(s.Scenes[i].Narration)))*perWord*10) / 10
	}
}

// budget returns the limits the text was written for.
func (s topicStoryboard) budget(preset string) monetize.Preset {
	if s.Length == nil {
		return monetize.PresetFor(preset)
	}
	return s.Length.Preset(preset)
}

func (s topicStoryboard) script() editorial.Script {
	out := editorial.Script{Title: s.AngleTitle, Promise: s.Promise, Answer: s.Answer, Hook: s.HookText, Caption: s.CaptionText}
	for _, sc := range s.Scenes {
		out.Scenes = append(out.Scenes, editorial.Scene{ID: sc.ID, Role: sc.Role, Text: sc.Narration, Stance: sc.Stance, Facts: sc.Facts})
	}
	return out
}
