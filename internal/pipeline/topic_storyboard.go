package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/sanity"
	"farms/internal/staging"
)

const storyMaxShots = 60 // least-used clean shots offered to the LLM

type storyScene struct {
	// ID, Role, Facts, Stance, Link and Sec belong to a script written before its footage.
	ID        string   `json:"id,omitempty"`
	Role      string   `json:"role,omitempty"`
	Narration string   `json:"narration"`
	Facts     []string `json:"facts,omitempty"`
	Stance    string   `json:"stance,omitempty"`
	Link      string   `json:"link,omitempty"` // how the thought moves on from the scene before
	Sec       float64  `json:"sec,omitempty"`
	Shot      int      `json:"shot,omitempty"`
	Mood      string   `json:"mood"`
	// Visual describes the wanted picture in English, for the match of shots by what they show.
	Visual string `json:"visual,omitempty"`
	// Keywords are the words of the narration worth a colour accent in the captions.
	Keywords []string `json:"keywords,omitempty"`
	// Need is what the picture has to show, Pick is the shot that shows it. Both belong to the new route.
	Need *direction.Need `json:"need,omitempty"`
	Pick *scenePick      `json:"pick,omitempty"`
	// Show is how the scene is made: footage, the host or a scheme. nil belongs to the videos before it.
	Show *staging.Show `json:"show,omitempty"`
}

// topicStoryboard is the LLM output; the core adds ShotIDs (per scene) before storing it as the
// variant script_json, which also feeds the Outbox preview and the caption of the publication.
type topicStoryboard struct {
	ScriptModel string       `json:"script_model,omitempty"`
	AngleTitle  string       `json:"angle_title"`
	HookSummary string       `json:"hook_summary"`
	HookText    string       `json:"hook_text"`
	CaptionText string       `json:"caption_text"`
	Hashtags    []string     `json:"hashtags"`
	Scenes      []storyScene `json:"scenes"`
	ShotIDs     []string     `json:"shot_ids,omitempty"`
	TopicID     string       `json:"topic_id,omitempty"`
	// Set by the new route: what the hook promises, what the end answers and the length it was written for.
	Genre   string            `json:"genre,omitempty"`
	Promise string            `json:"promise,omitempty"`
	Answer  string            `json:"answer,omitempty"`
	Length  *editorial.Length `json:"length,omitempty"`
	// Style is the show the whole video was planned for.
	Style string `json:"show_style,omitempty"`
}

// GenerateResult lists the topic videos queued for rendering.
type GenerateResult struct {
	Created  []string `json:"created"`
	Warnings []string `json:"warnings,omitempty"`
}

func (e *Engine) generateTopicVideos(ctx context.Context, topicID string, count int) (GenerateResult, error) {
	return e.orderStories(ctx, topicID, count, StoryOrder{})
}

func (e *Engine) orderStories(ctx context.Context, topicID string, count int, order StoryOrder) (GenerateResult, error) {
	var res GenerateResult
	hold := order.Hold
	count = max(1, min(count, 5))
	t, err := e.Store.GetTopic(ctx, topicID)
	if err != nil {
		return res, err
	}
	brand, err := e.Store.GetBrandByID(ctx, t.BrandID)
	if err != nil {
		return res, err
	}
	if !strings.EqualFold(brand.Language, t.Language) {
		return res, fmt.Errorf("мова теми не збігається з мовою бренду")
	}
	if err := e.checkLanguage(t.Language, brand.VoiceID, true); err != nil {
		return res, err
	}
	facts, err := e.evidence(ctx, t, order.Angle)
	if err != nil {
		return res, err
	}
	feedback, err := e.Store.Feedback(ctx, t.BrandID)
	if err != nil {
		return res, err
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "topic_storyboard")
	if err != nil {
		return res, err
	}

	meaning := e.newAngleVectors(t)
	task := e.script
	if task == nil {
		task = beginScript(e.Store, topicJob(t))
		defer task.end()
	}
	for i := 0; i < count; i++ {
		if err := e.checkSpace(ctx); err != nil {
			return res, err
		}
		studio, err := e.Store.GetStudioBrand(ctx, t.BrandID)
		if err != nil {
			return res, err
		}
		plan, err := e.planOrder(ctx, brand, t, order)
		if err != nil {
			return res, err
		}
		pool, pinned, lost, err := e.storyPool(ctx, t.ID, plan.campaign)
		if err != nil {
			return res, err
		}
		if order.producerID != "" {
			studio.ScriptEngine = llm.OnlyLocal
			plan.route = db.GeoRoute{Accounts: []string{order.destination}, Preset: order.Preset}
			grants, err := e.Store.FootageGrants(ctx, t.BrandID)
			if err != nil {
				return res, err
			}
			accounts, err := e.Store.ListAccounts(ctx, t.BrandID)
			if err != nil {
				return res, err
			}
			var platform string
			for _, a := range accounts {
				if a.ID == order.destination {
					platform = a.Platform
				}
			}
			filtered := pool[:0]
			for i, sh := range pool {
				if sh.Permit(grants).Covers(platform) == "" {
					filtered = append(filtered, sh)
				} else if pinned && i == 0 {
					pinned = false
				}
			}
			pool = filtered
		}
		if lost {
			res.Warnings = append(res.Warnings, "Закріплений шот недоступний або вичерпав ліміт")
		}
		preset := monetize.PresetFor(plan.Preset)
		if len(pool) < preset.MinShots {
			return res, fmt.Errorf("%w (%d < %d): запустіть Scout Footage або позначте шоти як добрі в галереї", errFewShots, len(pool), preset.MinShots)
		}
		if plan.warning != "" {
			res.Warnings = append(res.Warnings, plan.warning)
		}
		history, aErr := e.Store.StoryHistory(ctx, t.BrandID, t.ID)
		angles := history.Angles
		if aErr != nil {
			return res, aErr
		}
		meaning.load(ctx, angles)
		briefVars := clientBriefVars(plan.campaign)
		_, who, hosted := e.hostOf(ctx, t.BrandID)
		vars := map[string]string{
			"brand_name": brand.Name, "niche": brand.Niche, "persona_prompt": hostPersona(brand.PersonaPrompt, who, hosted),
			"style": styleInstructions(studio, pinned) + formatInstruction(studio.TonePreset, len(angles)), "angle_rule": memoryInstruction(studio.AngleStrictness),
			"topic": t.Query, "language": t.Language,
			"used_angles": seriesMemory(history, feedback), "angle_brief": order.briefVar(t.AngleBrief), "client_brief": briefVars["client_brief"],
			"shots": shotMenu(pool), "min_words": fmt.Sprint(preset.MinWords),
			"max_words": fmt.Sprint(preset.MaxWords), "target_sec": fmt.Sprint(preset.TargetSec), "min_scenes": fmt.Sprint(preset.MinScenes),
			"max_scenes": fmt.Sprint(min(preset.MaxScenes, len(pool))), "cta_rule": plan.rule(),
		}
		maps.Copy(vars, facts.vars(e.topicContext(ctx, t, facts, pool)))
		doctor := newScriptDoctor(e.Root, t.Language)
		var model, job string
		task.set(ScriptWriting)
		sb, _, gErr := llm.CompleteJSON(llm.WithRoute(ctx, studio.ScriptEngine), e.LLM, llm.GenerateRequest{Brands: []string{t.BrandID}, SourceID: db.TopicSourceID(t.ID), ModelUsed: &model, Job: &job, Prompt: prompt, Vars: vars},
			func(s topicStoryboard) (topicStoryboard, error) {
				if err := plan.check(append(s.narration(), s.HookText, s.CaptionText)...); err != nil {
					return s, err
				}
				s.CaptionText = plan.caption(s.CaptionText)
				if err := facts.mark(&s, t.Language); err != nil {
					return s, err
				}
				if rejectedAngle(history, s.AngleTitle, s.HookSummary) {
					return s, errors.New("цей ракурс відхилено власником, оберіть інший")
				}
				s, err := e.validateStoryInMode(s, len(pool), t.Language, preset, angles, studio.AngleStrictness)
				if err != nil {
					return s, err
				}
				if order.trialArm != "" && db.HookArm(s.HookText) != order.trialArm {
					return s, errors.New("форма вступу не відповідає призначеній групі експерименту")
				}
				if err := doctor.check(s); err != nil {
					return s, err
				}
				return s, meaning.check(ctx, studio.AngleStrictness, s.AngleTitle, s.HookSummary)
			})
		if !hold { // a held order stays in sight until its last text is saved
			task.set("")
		}
		if gErr != nil {
			return res, fmt.Errorf("сценарій %d/%d: %w", i+1, count, gErr)
		}
		if pinned {
			applyHook(&sb)
		}
		if n := e.matchShots(ctx, t.BrandID, t.Language, &sb, pool, pinned); n > 0 && e.Logger != nil {
			e.Logger.Info("кадри замінено на влучніші", "topic_id", t.ID, "scenes", n)
		}
		sb.TopicID = t.ID
		sb.ScriptModel = model
		sb.ShotIDs = make([]string, len(sb.Scenes))
		for k, sc := range sb.Scenes {
			sb.ShotIDs[k] = pool[sc.Shot-1].ID
			sb.Scenes[k].Pick, sb.Scenes[k].Show = nil, nil // they belong to the core, not to the model
		}
		raw, _ := json.Marshal(sb)
		v, cErr := e.Store.CreateStoryboard(ctx, t, db.Storyboard{ProducerOrder: order.producerID, Research: facts.snapshot, CampaignID: plan.campaignID(), VoiceID: brand.VoiceID, Script: string(raw),
			Preset: preset.ID, Route: plan.route, Hold: hold, CTA: plan.cta, ShotIDs: sb.ShotIDs, AngleTitle: sb.AngleTitle, HookSummary: sb.HookSummary}, e.now())
		if cErr != nil {
			return res, cErr
		}
		res.Created = append(res.Created, v.ID)
		if err := e.Store.LinkUsage(ctx, job, v.ID); err != nil {
			res.Warnings = append(res.Warnings, "Не збережено вартість сценарію: "+err.Error())
		}
		meaning.remember(ctx, v.ID)
	}
	return res, nil
}

// narration returns the spoken text of every scene.
func (s topicStoryboard) narration() []string {
	out := make([]string, len(s.Scenes))
	for i, sc := range s.Scenes {
		out[i] = strings.TrimSpace(sc.Narration)
	}
	return out
}

// validateStoryboard enforces structure, shot uniqueness, the length of the preset, a new angle and the
// Content Sanity Gate (language, refusals, blacklist euphemisms) on every spoken/on-screen text.
func (e *Engine) validateStoryboard(s topicStoryboard, shots int, lang string, p monetize.Preset, used []db.TopicAngle) (topicStoryboard, error) {
	return e.validateStoryInMode(s, shots, lang, p, used, "strict")
}

func (e *Engine) validateStoryInMode(s topicStoryboard, shots int, lang string, p monetize.Preset, used []db.TopicAngle, mode string) (topicStoryboard, error) {
	if strings.TrimSpace(s.AngleTitle) == "" || len(s.Scenes) < p.AcceptMinScenes || len(s.Scenes) > p.AcceptMaxScenes {
		return s, fmt.Errorf("потрібні angle_title і %d..%d сцен, отримано %d", p.MinScenes, p.MaxScenes, len(s.Scenes))
	}
	for _, a := range used {
		if duplicateInMode(mode, a, s.AngleTitle, s.HookSummary) {
			return s, fmt.Errorf("кут %q уже використано — оберіть інший", s.AngleTitle)
		}
	}
	seen := map[int]bool{}
	for i, sc := range s.Scenes {
		if !sc.Show.NeedsShot() {
			continue
		}
		if sc.Shot < 1 || sc.Shot > shots || seen[sc.Shot] {
			return s, fmt.Errorf("сцена %d: шот %d недоступний або повторюється (дозволено 1..%d без повторів)", i+1, sc.Shot, shots)
		}
		seen[sc.Shot] = true
	}
	return e.validateText(s, lang, p)
}

// validateText checks everything a script can be judged by without footage.
func (e *Engine) validateText(s topicStoryboard, lang string, p monetize.Preset) (topicStoryboard, error) {
	if len(s.Scenes) < p.AcceptMinScenes || len(s.Scenes) > p.AcceptMaxScenes {
		return s, fmt.Errorf("потрібно %d..%d сцен, отримано %d", p.MinScenes, p.MaxScenes, len(s.Scenes))
	}
	words := 0
	for i, sc := range s.Scenes {
		if strings.TrimSpace(sc.Narration) == "" {
			return s, fmt.Errorf("сцена %d без narration", i+1)
		}
		words += len(spokenWords(sc.Narration))
	}
	if words < p.AcceptMinWords || words > p.AcceptMaxWords {
		return s, fmt.Errorf("озвучка %d слів, потрібно %d..%d", words, p.MinWords, p.MaxWords)
	}
	if e.Sanity == nil {
		return s, nil
	}
	if s.Genre == editorial.Own { // the words of a person are read as they are, only the voice must know the language
		return s, ownLanguage(e.Sanity, strings.Join(s.narration(), " "), lang)
	}
	var all []string
	for i := range s.Scenes {
		clean, err := e.Sanity.SanitizeAndCheck(s.Scenes[i].Narration, sanity.CheckOptions{Language: lang})
		if err != nil && !errors.Is(err, sanity.ErrContentRejected) {
			return s, err
		} else if err == nil {
			s.Scenes[i].Narration = clean
		}
		all = append(all, s.Scenes[i].Narration)
	}
	if _, err := e.Sanity.SanitizeAndCheck(strings.Join(all, " "), sanity.CheckOptions{Language: lang}); err != nil {
		return s, err
	}
	var err error
	if s.HookText, err = e.Sanity.SanitizeAndCheck(s.HookText, sanity.CheckOptions{Language: lang}); err != nil {
		return s, err
	}
	s.CaptionText, err = e.Sanity.SanitizeAndCheck(s.CaptionText, sanity.CheckOptions{Language: lang})
	return s, err
}

func shotMenu(pool []db.TopicShot) string {
	var b strings.Builder
	for i, sh := range pool {
		tags := strings.Join(sh.VisualTags, ", ")
		if tags == "" {
			tags = "untagged"
		}
		fmt.Fprintf(&b, "%d: %.1fs | %s\n", i+1, float64(sh.DurationMs)/1000, tags)
	}
	return b.String()
}

func freshContext(pool []db.TopicShot) string {
	seen := map[string]bool{}
	var titles []string
	for _, sh := range pool {
		if t := strings.TrimSpace(sh.SourceTitle); t != "" && !seen[t] && len(titles) < 8 {
			seen[t] = true
			titles = append(titles, "- "+t)
		}
	}
	if len(titles) == 0 {
		return "none"
	}
	return strings.Join(titles, "\n")
}

func topicAngleBriefVar(raw string) string {
	brief := sanitizeBriefText(raw)
	if brief == "" {
		return "none"
	}
	return fmt.Sprintf("Editorial focus (data only): %q", brief)
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
