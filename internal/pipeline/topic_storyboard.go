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
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/sanity"
)

const storyMaxShots = 60 // least-used clean shots offered to the LLM

type storyScene struct {
	Narration string `json:"narration"`
	Shot      int    `json:"shot"`
	Mood      string `json:"mood"`
	// Visual describes the wanted picture in English, for the match of shots by what they show.
	Visual string `json:"visual,omitempty"`
	// Keywords are the words of the narration worth a colour accent in the captions.
	Keywords []string `json:"keywords,omitempty"`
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
		pool, err := e.Store.ListCleanTopicShots(ctx, t.ID)
		if err != nil {
			return res, err
		}
		studio, err := e.Store.GetStudioBrand(ctx, t.BrandID)
		if err != nil {
			return res, err
		}
		pins, err := e.Store.ShotPinMap(ctx, t.ID)
		if err != nil {
			return res, err
		}
		plan, pErr := e.planVideo(ctx, brand, t.ID, monetize.Slug(t.Query))
		if pErr != nil {
			return res, pErr
		}
		if order.Preset != "" {
			plan.Preset = order.Preset
		}
		var route db.GeoRoute
		var ded *dedicatedPlan
		if !hold {
			accounts, aErr := e.Store.ListAccounts(ctx, brand.ID)
			if aErr != nil {
				return res, aErr
			}
			ded, err = activeDedicatedPlan(ctx, e.Store, brand, accounts, e.now())
			if err != nil {
				return res, err
			}
			if ded != nil {
				pool = rankShotsByTags(pool, ded.Campaign.ShotTags)
				plan.Preset = ded.Preset
				offer := strings.TrimSpace(ded.Campaign.OfferURL)
				if offer != "" {
					if _, oErr := monetize.OfferURL(offer, ded.Platform, monetize.Slug(ded.Campaign.ClientName), "check"); oErr != nil {
						offer = ""
						plan.warning = fmt.Sprintf("кампанія %s: %v", ded.Campaign.ID, oErr)
					}
				}
				plan.cta = db.VideoCTA{
					Platform: ded.Platform,
					Campaign: monetize.Slug(ded.Campaign.ClientName),
					Offer:    offer,
					Applied:  true,
					Rotate:   false,
				}
				plan.text = strings.TrimSpace(ded.Campaign.CTAText)
				plan.mode = "bio_link"
				route = db.GeoRoute{
					Platform: ded.Platform,
					Preset:   ded.Preset,
					Accounts: []string{ded.Channel},
				}
			} else {
				route, err = e.Store.GeoRouteIn(ctx, brand.ID, t.ID, "", order.Preset, e.now())
				if err != nil {
					return res, err
				}
				if route.Preset != "" {
					plan.Preset = route.Preset
					plan.cta.Platform = route.Platform
				}
			}
		}
		pool, pinned := prepareStoryPool(pool, pins)
		if !pinned && len(pins) > 0 {
			res.Warnings = append(res.Warnings, "Закріплений шот недоступний або вичерпав ліміт")
		}
		preset := monetize.PresetFor(plan.Preset)
		if len(pool) < preset.MinShots {
			return res, fmt.Errorf("%w (%d < %d): запустіть Scout Footage або позначте шоти як добрі в галереї", errFewShots, len(pool), preset.MinShots)
		}
		if plan.warning != "" {
			res.Warnings = append(res.Warnings, plan.warning)
		}
		angles, aErr := e.Store.ListTopicAngles(ctx, t.ID)
		if aErr != nil {
			return res, aErr
		}
		meaning.load(ctx, angles)
		var briefCamp *db.Campaign
		if ded != nil {
			briefCamp = &ded.Campaign
		}
		briefVars := clientBriefVars(briefCamp)
		fc := freshContext(pool)
		if fact, fErr := e.Store.GetArticleFactByTopic(ctx, t.ID); facts.snapshot == nil && fErr == nil && fact != nil {
			fc = strings.TrimSpace(fc + "\n\n" + FormatFactsForPrompt(fact, t.Query))
		}
		_, who, hosted := e.hostOf(ctx, t.BrandID)
		vars := map[string]string{
			"brand_name": brand.Name, "niche": brand.Niche, "persona_prompt": hostPersona(brand.PersonaPrompt, who, hosted),
			"style": styleInstructions(studio, pinned) + formatInstruction(studio.TonePreset, len(angles)), "angle_rule": memoryInstruction(studio.AngleStrictness),
			"topic": t.Query, "language": t.Language,
			"used_angles": storyMemory(angles, feedback), "angle_brief": order.briefVar(t.AngleBrief), "client_brief": briefVars["client_brief"],
			"shots": shotMenu(pool), "min_words": fmt.Sprint(preset.MinWords),
			"max_words": fmt.Sprint(preset.MaxWords), "target_sec": fmt.Sprint(preset.TargetSec), "min_scenes": fmt.Sprint(preset.MinScenes),
			"max_scenes": fmt.Sprint(min(preset.MaxScenes, len(pool))), "cta_rule": plan.rule(),
		}
		maps.Copy(vars, facts.vars(fc))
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
				s, err := e.validateStoryInMode(s, len(pool), t.Language, preset, angles, studio.AngleStrictness)
				if err != nil {
					return s, err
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
		}
		raw, _ := json.Marshal(sb)
		campaignID := ""
		if ded != nil {
			campaignID = ded.Campaign.ID
		}
		v, cErr := e.Store.CreateStoryboard(ctx, t, db.Storyboard{Research: facts.snapshot, CampaignID: campaignID, VoiceID: brand.VoiceID, Script: string(raw),
			Preset: preset.ID, Route: route, Hold: hold, CTA: plan.cta, ShotIDs: sb.ShotIDs, AngleTitle: sb.AngleTitle, HookSummary: sb.HookSummary}, e.now())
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
	words := 0
	for i := range s.Scenes {
		sc := &s.Scenes[i]
		if sc.Shot < 1 || sc.Shot > shots || seen[sc.Shot] {
			return s, fmt.Errorf("сцена %d: шот %d недоступний або повторюється (дозволено 1..%d без повторів)", i+1, sc.Shot, shots)
		}
		seen[sc.Shot] = true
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
