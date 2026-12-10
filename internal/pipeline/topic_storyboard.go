package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/sanity"
)

// Storyboard limits: ~40 s of voice at 130..160 words/min, 5..10 scenes, enough distinct shots.
const (
	storyTargetSec = 40
	storyMinScenes = 5
	storyMaxScenes = 10
	storyMinShots  = 6
	storyMaxShots  = 60 // least-used clean shots offered to the LLM
)

type storyScene struct {
	Narration string `json:"narration"`
	Shot      int    `json:"shot"`
	Mood      string `json:"mood"`
}

// topicStoryboard is the LLM output; the core adds ShotIDs (per scene) before storing it as the
// variant script_json, which also feeds the Outbox preview and the caption of the publication.
type topicStoryboard struct {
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

// GenerateTopicVideos writes `count` storyboards (Gemini, strict task) with angle memory and queues
// each as a MUTATED topic_autopilot variant; the next pipeline pass voices and renders them.
func GenerateTopicVideos(ctx context.Context, o PassOptions, topicID string, count int) (GenerateResult, error) {
	var res GenerateResult
	err := withLockedEngine(ctx, o, func(eng *Engine, _ string) error {
		var gErr error
		res, gErr = eng.generateTopicVideos(ctx, topicID, count)
		return gErr
	})
	return res, err
}

func (e *Engine) generateTopicVideos(ctx context.Context, topicID string, count int) (GenerateResult, error) {
	var res GenerateResult
	count = max(1, min(count, 5))
	t, err := e.Store.GetTopic(ctx, topicID)
	if err != nil {
		return res, err
	}
	brand, err := e.Store.GetBrandByID(ctx, t.BrandID)
	if err != nil {
		return res, err
	}
	pool, err := e.Store.ListCleanTopicShots(ctx, t.ID)
	if err != nil {
		return res, err
	}
	if len(pool) < storyMinShots {
		return res, fmt.Errorf("замало чистих планів (%d < %d): запустіть Scout Footage або позначте шоти як добрі в галереї", len(pool), storyMinShots)
	}
	pool = pool[:min(len(pool), storyMaxShots)]
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "topic_storyboard")
	if err != nil {
		return res, err
	}
	minW, maxW := storyTargetSec*130/60, storyTargetSec*160/60

	for i := 0; i < count; i++ {
		angles, aErr := e.Store.ListTopicAngles(ctx, t.ID)
		if aErr != nil {
			return res, aErr
		}
		vars := map[string]string{
			"brand_name": brand.Name, "niche": brand.Niche, "persona_prompt": orDash(brand.PersonaPrompt),
			"topic": t.Query, "language": t.Language, "fresh_context": freshContext(pool),
			"used_angles": usedAngles(angles), "shots": shotMenu(pool), "min_words": fmt.Sprint(minW),
			"max_words": fmt.Sprint(maxW), "target_sec": fmt.Sprint(storyTargetSec), "min_scenes": fmt.Sprint(storyMinScenes),
			"max_scenes": fmt.Sprint(storyMaxScenes), "cta_text": orDash(brand.CTAText),
		}
		sb, _, gErr := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{Prompt: prompt, Vars: vars},
			func(s topicStoryboard) (topicStoryboard, error) {
				return e.validateStoryboard(s, len(pool), t.Language, minW, maxW, angles)
			})
		if gErr != nil {
			return res, fmt.Errorf("сценарій %d/%d: %w", i+1, count, gErr)
		}
		sb.TopicID = t.ID
		sb.ShotIDs = make([]string, len(sb.Scenes))
		for k, sc := range sb.Scenes {
			sb.ShotIDs[k] = pool[sc.Shot-1].ID
		}
		raw, _ := json.Marshal(sb)
		v, cErr := e.Store.CreateTopicVideo(ctx, t, brand.VoiceID, string(raw), e.now())
		if cErr != nil {
			return res, cErr
		}
		if aErr := e.Store.AddTopicAngle(ctx, db.TopicAngle{TopicID: t.ID, AngleTitle: sb.AngleTitle,
			HookSummary: sb.HookSummary, VariantID: v.ID}, e.now()); aErr != nil {
			return res, aErr
		}
		res.Created = append(res.Created, v.ID)
	}
	return res, nil
}

// validateStoryboard enforces structure, shot uniqueness, word budget, a new angle and the
// Content Sanity Gate (language, refusals, blacklist euphemisms) on every spoken/on-screen text.
func (e *Engine) validateStoryboard(s topicStoryboard, shots int, lang string, minW, maxW int, used []db.TopicAngle) (topicStoryboard, error) {
	if strings.TrimSpace(s.AngleTitle) == "" || len(s.Scenes) < storyMinScenes-1 || len(s.Scenes) > storyMaxScenes+2 {
		return s, fmt.Errorf("потрібні angle_title і %d..%d сцен, отримано %d", storyMinScenes, storyMaxScenes, len(s.Scenes))
	}
	for _, a := range used {
		if strings.EqualFold(strings.TrimSpace(a.AngleTitle), strings.TrimSpace(s.AngleTitle)) {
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
	if words < minW*8/10 || words > maxW*12/10 {
		return s, fmt.Errorf("озвучка %d слів, потрібно %d..%d", words, minW, maxW)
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

func usedAngles(angles []db.TopicAngle) string {
	if len(angles) == 0 {
		return "none"
	}
	var b strings.Builder
	for _, a := range angles {
		fmt.Fprintf(&b, "- %s: %s\n", a.AngleTitle, a.HookSummary)
	}
	return b.String()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
