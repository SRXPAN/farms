package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/research"
	"farms/internal/sanity"
)

// ErrScriptChanged asks the author to reopen the script: somebody else has changed it.
var ErrScriptChanged = errors.New("сценарій змінився, відкрийте його знову")

// ErrPostHeld names the real reason: the file belongs to a post that is planned or may already be out.
var ErrPostHeld = errors.New("допис цього відео заплановано або він уже міг вийти, тому файл не змінюється. Зніміть допис із розкладу або звірте його з платформою")

// CanRemake lets a finished video be checked or mounted again only while the seen version is current.
func CanRemake(v db.VariantView, revision string) error {
	if v.PostHeld {
		return ErrPostHeld
	}
	if revision == "" || RemountRevision(v) != revision {
		return ErrScriptChanged
	}
	return nil
}

// IsDonorDraft reports a donor script that waits for its author.
func IsDonorDraft(v db.VariantView) bool {
	return v.RecipeID != db.TopicRecipeID && v.Status == "MUTATED" && v.StoryboardHold && !v.PostHeld
}

// DraftRevision is StoryRevision that also covers donor drafts.
func DraftRevision(v db.VariantView) string {
	if IsDonorDraft(v) {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(v.ID+v.UpdatedAt+v.Status+v.ScriptJSON)))
	}
	return StoryRevision(v)
}

// openDraft returns the script only while the revision seen by the author is still current.
func openDraft(ctx context.Context, s *db.Store, id, revision string) (db.VariantView, error) {
	v, err := s.GetVariantView(ctx, id)
	if err != nil {
		return v, err
	}
	if current := DraftRevision(v); current == "" || current != revision {
		return v, ErrScriptChanged
	}
	return v, nil
}

// SaveHook changes the opening and, when a caption is given, the caption of a script. The script goes back
// to the drafts without voicing.
func SaveHook(ctx context.Context, s *db.Store, root, id, revision, hook string, caption *string, now time.Time) error {
	v, err := openDraft(ctx, s, id, revision)
	if err != nil {
		return err
	}
	if !IsDonorDraft(v) {
		editor, err := OpenStory(ctx, s, id)
		if err != nil {
			return err
		}
		edit := editor.Edit
		edit.Hook = strings.TrimSpace(hook)
		if caption != nil {
			edit.Caption = strings.TrimSpace(*caption)
		}
		plan, err := editor.Prepare(root, edit)
		if err != nil {
			return err
		}
		if err := plan.SaveDraft(ctx, s, now); err != nil {
			return ErrScriptChanged
		}
		return nil
	}
	var out captionLLMOutput
	if err := json.Unmarshal([]byte(v.ScriptJSON), &out); err != nil {
		return err
	}
	out.HookText = strings.TrimSpace(hook)
	if caption != nil {
		out.CaptionText = strings.TrimSpace(*caption)
	}
	if out.HookText == "" || out.CaptionText == "" || utf8.RuneCountInString(out.HookText) > 300 || utf8.RuneCountInString(out.CaptionText) > 2200 {
		return errors.New("перевірте хук і підпис")
	}
	policy, err := draftPolicy(ctx, s, v)
	if err != nil {
		return err
	}
	if err := policy.check(out.HookText, out.CaptionText); err != nil {
		return err
	}
	clip, err := s.GetClip(ctx, v.ClipID)
	if err != nil {
		return err
	}
	reader := Engine{Cache: llm.NewCache(filepath.Join(root, "data", "cache"))}
	for _, p := range reader.donorProblems(clip, v.Language, out.HookText, out.CaptionText) {
		if p.Level == editorial.Block { // the rest is for the author to decide
			return fmt.Errorf("%s. %s", p.Why, p.Fix)
		}
	}
	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	if err != nil {
		return errors.New("не вдалося завантажити Sanity Gate")
	}
	for _, text := range []*string{&out.HookText, &out.CaptionText} {
		if *text, err = gate.SanitizeAndCheck(*text, sanity.CheckOptions{Language: v.Language}); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	if err := s.SaveDonorScript(ctx, v.Variant, string(raw), now); err != nil {
		return ErrScriptChanged
	}
	return nil
}

func draftPolicy(ctx context.Context, s *db.Store, v db.VariantView) (videoPlan, error) {
	var p videoPlan
	brand, err := s.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return p, err
	}
	accounts, err := s.ListAccounts(ctx, v.BrandID)
	if err != nil {
		return p, err
	}
	p.mode, p.text = resolveBrandCTA(brand, accounts)
	p.cta.Applied = v.CTAApplied
	return p, nil
}

// ApproveDraft voices, renders and checks one approved script. Publishing stays with its own stages.
func ApproveDraft(ctx context.Context, o PassOptions, id, revision string) (RunSummary, error) {
	v, err := openDraft(ctx, o.Store, id, revision)
	if err != nil {
		return RunSummary{}, err
	}
	if !IsDonorDraft(v) {
		editor, err := OpenStory(ctx, o.Store, id)
		if err != nil {
			return RunSummary{}, err
		}
		plan, err := editor.Prepare(o.Root, editor.Edit)
		if err != nil {
			return RunSummary{}, err
		}
		return plan.Render(ctx, o)
	}
	var sum RunSummary
	err = withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		if err := e.Store.ReleaseDonorDraft(ctx, v.Variant, e.now()); err != nil {
			return ErrScriptChanged
		}
		var err error
		sum, err = e.renderOne(ctx, boot, id)
		return err
	})
	return sum, err
}

// RewriteOrder asks for another version of one part. Current is the text on the screen, saved or not.
type RewriteOrder struct {
	VariantID string `json:"variant_id"`
	Revision  string `json:"revision"`
	Part      string `json:"part"` // hook | scene
	Scene     int    `json:"scene_idx"`
	Current   string `json:"current"`
}

type rewriteOutput struct {
	Text string `json:"text"`
}

// RewritePart returns a suggestion and saves nothing: the author accepts it with the usual save.
func RewritePart(ctx context.Context, o PassOptions, r RewriteOrder) (string, error) {
	var text string
	v, err := openDraft(ctx, o.Store, r.VariantID, r.Revision)
	if err != nil {
		return "", err
	}
	err = withLockedEngine(ctx, o, func(e *Engine, _ string) error {
		var err error
		text, err = e.rewritePart(ctx, v, r)
		return err
	})
	return text, err
}

func (e *Engine) rewritePart(ctx context.Context, v db.VariantView, r RewriteOrder) (string, error) {
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil {
		return "", err
	}
	part, current, words := "the on-screen hook", sb.HookText, [2]int{5, 12}
	script := "Hook: " + sb.HookText
	for i, sc := range sb.Scenes {
		script += fmt.Sprintf("\nScene %d: %s", i+1, sc.Narration)
	}
	if IsDonorDraft(v) {
		clip, err := e.Store.GetClip(ctx, v.ClipID)
		if err != nil {
			return "", err
		}
		script += "\nSpeech of the video: " + e.sliceTranscriptText(clip)
	}
	facts, _, err := videoEvidence(ctx, e.Store, v.ID)
	if err != nil {
		return "", err
	}
	label := false // the first scene of an invented story carries its mark
	if facts != nil {
		script += "\n" + facts.Prompt()
		label = facts.Kind == "fiction" && r.Part == "scene" && r.Scene == 0
	}
	switch {
	case r.Part == "hook":
	case r.Part == "scene" && r.Scene >= 0 && r.Scene < len(sb.Scenes):
		current = sb.Scenes[r.Scene].Narration
		part = fmt.Sprintf("the narration of scene %d of %d", r.Scene+1, len(sb.Scenes))
		// The whole script must stay inside its length, so a scene keeps its own.
		n := len(spokenWords(current))
		words = [2]int{max(3, n-3), n + 3}
	default:
		return "", errors.New("невідома частина сценарію")
	}
	problem := "none"
	text, err := e.Store.ScriptText(ctx, v.ID)
	if err != nil {
		return "", err
	}
	for _, p := range ReadReview(text).Problems {
		if p.Scene == editorial.OfHook && r.Part == "hook" || r.Part == "scene" && p.Scene != "" && p.Scene == sb.Scenes[r.Scene].ID {
			problem = p.Why + ". " + p.Fix
			break
		}
	}
	if t := strings.TrimSpace(r.Current); t != "" {
		current = t
	}
	brand, err := e.Store.GetBrandByID(ctx, v.BrandID)
	if err != nil {
		return "", err
	}
	studio, err := e.Store.GetStudioBrand(ctx, v.BrandID)
	if err != nil {
		return "", err
	}
	policy, err := draftPolicy(ctx, e.Store, v)
	if err != nil {
		return "", err
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "rewrite_part")
	if err != nil {
		return "", err
	}
	// Without SourceID the answer is never cached: a second press must give another version.
	out, _, err := llm.CompleteJSON(llm.WithRoute(ctx, studio.ScriptEngine), e.LLM, llm.GenerateRequest{
		Brands: []string{v.BrandID}, VariantID: v.ID, Prompt: prompt, Vars: map[string]string{
			"language": v.Language, "brand_name": brand.Name, "niche": brand.Niche, "persona_prompt": orDash(brand.PersonaPrompt),
			"script": script, "part": part, "current": fmt.Sprintf("%q", current), "problem": problem,
			"min_words": fmt.Sprint(words[0]), "max_words": fmt.Sprint(words[1]),
		}}, func(res rewriteOutput) (rewriteOutput, error) {
		n := len(spokenWords(res.Text))
		if n < words[0]-2 || n > words[1]+4 {
			return res, fmt.Errorf("%d слів, потрібно %d..%d", n, words[0], words[1])
		}
		if strings.EqualFold(strings.TrimSpace(res.Text), strings.TrimSpace(current)) {
			return res, errors.New("текст не змінився")
		}
		if missing := research.Unproven(res.Text, []string{script, current}); len(missing) > 0 && (facts == nil || facts.Kind != "fiction") {
			return res, fmt.Errorf("цих чисел немає в сценарії: %s", strings.Join(missing, ", "))
		}
		if label && !research.SaysFiction(res.Text) {
			return res, errNoMark
		}
		if err := policy.check(res.Text); err != nil {
			return res, err
		}
		var err error
		res.Text, err = e.Sanity.SanitizeAndCheck(res.Text, sanity.CheckOptions{Language: v.Language})
		return res, err
	})
	return strings.TrimSpace(out.Text), err
}

// SpokenSeconds estimates the spoken length: the preset ties its word budget to its target length.
func SpokenSeconds(words int, preset string) int {
	p := monetize.PresetFor(preset)
	return (words*p.TargetSec*2 + (p.MinWords+p.MaxWords)/2) / (p.MinWords + p.MaxWords)
}
