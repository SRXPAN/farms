package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/editorial"
	"farms/internal/llm"
	"farms/internal/monetize"
	"farms/internal/sanity"
	"farms/internal/triage"
)

func (e *Engine) donorJob(ctx context.Context, sourceID, stage, variantID string, brands ...string) ScriptJob {
	job := ScriptJob{Stage: stage, SourceType: "donor", SourceID: sourceID, VariantID: variantID, Brands: brands, Total: 1}
	if src, err := e.Store.GetSource(ctx, sourceID); err == nil {
		job.Title = src.Title
	}
	return job
}

// writeCaption writes the hook and the caption of one donor fragment. The fragment keeps its own speech.
func (e *Engine) writeCaption(ctx context.Context, v db.Variant, clip db.SourceClip, brand db.Brand, plan videoPlan, prompt llm.LoadedPrompt, job *string) (captionLLMOutput, error) {
	var model string
	out, _, err := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{Brands: []string{brand.ID}, VariantID: v.ID, Job: job,
		ModelUsed: &model,
		SourceID:  clip.SourceID,
		Prompt:    prompt,
		Vars: map[string]string{
			"language": v.Language, "brand_name": brand.Name, "niche": brand.Niche,
			"persona_prompt": brand.PersonaPrompt, "cta_rule": plan.rule(), "clip_transcript": e.sliceTranscriptText(clip),
		},
	}, func(res captionLLMOutput) (captionLLMOutput, error) {
		if model != "" {
			res.ScriptModel = model
		}
		if err := plan.check(res.HookText, res.CaptionText); err != nil {
			return res, err
		}
		if p := e.donorProblems(clip, v.Language, res.HookText, res.CaptionText); len(p) > 0 {
			return res, fmt.Errorf("%s. %s", p[0].Why, p[0].Fix)
		}
		res.CaptionText = plan.caption(res.CaptionText)
		h, hErr := e.Sanity.SanitizeAndCheck(res.HookText, sanity.CheckOptions{Language: v.Language})
		if hErr != nil {
			return res, hErr
		}
		ct, ctErr := e.Sanity.SanitizeAndCheck(res.CaptionText, sanity.CheckOptions{Language: v.Language})
		if ctErr != nil {
			return res, ctErr
		}
		res.HookText, res.CaptionText = h, ct
		return res, nil
	})
	return out, err
}

func (e *Engine) donorProblems(clip db.SourceClip, language, hook, caption string) []editorial.Problem {
	var tx transcriptFile
	_, _ = e.Cache.LoadTranscript(clip.SourceID, &tx, nil)
	return editorial.CheckDonor(hook, caption, e.sliceTranscriptText(clip), sanity.NormalizeLang(tx.Language) == sanity.NormalizeLang(language))
}

// Donor is an imported video whose fragments are ready for a script.
type Donor struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Platform    string   `json:"platform"`
	DurationSec *float64 `json:"duration_sec"`
	Clips       int      `json:"clips"`
	FreeClips   int      `json:"free_clips"` // fragments no video was made from
}

// ReadyDonors lists the ready imports a brand may use: the same language and an allowed subscription.
func ReadyDonors(ctx context.Context, s *db.Store, brand db.Brand) ([]Donor, error) {
	list, err := s.ListImports(ctx)
	if err != nil {
		return nil, err
	}
	allowed, err := s.Subscriptions(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := s.DonorClips(ctx)
	if err != nil {
		return nil, err
	}
	out := []Donor{}
	for _, src := range list {
		if src.State != db.SourceReady || counts[src.ID][0] == 0 || !donorFits(src, brand, allowed) {
			continue
		}
		out = append(out, Donor{src.ID, src.Title, src.OriginPlatform, src.DurationSec, counts[src.ID][0], counts[src.ID][1]})
	}
	return out, nil
}

func donorFits(src db.Source, brand db.Brand, allowed db.Subscriptions) bool {
	if only := allowed[src.ID]; only != nil && !only[brand.ID] {
		return false
	}
	var passport triage.Passport
	_ = json.Unmarshal([]byte(src.TriageJSON), &passport)
	brand.Status = "ACTIVE" // a paused brand still writes drafts by hand
	fit, _ := matchingBrands([]db.Brand{brand}, passport.Language)
	return len(fit) == 1
}

// ErrNoFreeClip means that every fragment of the donor already has a video.
var ErrNoFreeClip = errors.New("усі фрагменти цього відео вже використано")

// DraftDonor writes the hook and the caption for the best unused fragment and holds them for the author.
func DraftDonor(ctx context.Context, o PassOptions, sourceID, brandID string) (string, error) {
	job := ScriptJob{Stage: ScriptPrepare, SourceType: "donor", SourceID: sourceID, Brands: []string{brandID}, Total: 1}
	if src, err := o.Store.GetSource(ctx, sourceID); err == nil {
		job.Title = src.Title
	}
	task := beginScript(o.Store, job)
	defer task.end()
	var id string
	err := withLockedEngine(ctx, o, func(e *Engine, _ string) error {
		var err error
		e.script = task
		id, err = e.draftDonor(ctx, sourceID, brandID)
		return err
	})
	return id, err
}

func (e *Engine) draftDonor(ctx context.Context, sourceID, brandID string) (string, error) {
	brand, err := e.Store.GetBrandByID(ctx, brandID)
	if err != nil {
		return "", err
	}
	if err := e.checkSpace(ctx); err != nil {
		return "", err
	}
	free, err := e.Store.FreeClips(ctx, sourceID)
	if err != nil {
		return "", err
	}
	var clip *db.SourceClip
	for i := range free {
		if _, err := os.Stat(*free[i].ClipPath); err == nil {
			clip = &free[i]
			break
		}
	}
	if clip == nil {
		return "", ErrNoFreeClip
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "caption")
	if err != nil {
		return "", err
	}
	campaign := monetize.Slug(brand.UTMCampaign)
	if campaign == "" {
		campaign = monetize.Slug(brand.Slug)
	}
	plan, err := e.planVideo(ctx, brand, "", campaign)
	if err != nil {
		return "", err
	}
	v := db.Variant{ClipID: clip.ID, BrandID: brand.ID, RecipeID: clip.RecipeID, Language: brand.Language, TemplateID: brand.TemplateID, HookType: "llm_hook"}
	if e.script != nil {
		e.script.set(ScriptWriting)
	}
	var job string
	out, err := e.writeCaption(ctx, v, *clip, brand, plan, prompt, &job)
	if err != nil {
		return "", fmt.Errorf("сценарій: %w", err)
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	v.ScriptJSON = string(raw)
	v, err = e.Store.CreateDonorDraft(ctx, v, plan.cta, e.now())
	if err != nil {
		return "", err
	}
	if err := e.Store.LinkUsage(ctx, job, v.ID); err != nil && e.Logger != nil {
		e.Logger.Warn("вартість сценарію не збережено", "variant_id", v.ID, "err", err)
	}
	return v.ID, nil
}

// FragmentText returns the speech of a donor fragment from the cached transcript.
func FragmentText(root string, clip db.SourceClip) string {
	e := Engine{Cache: llm.NewCache(filepath.Join(root, "data", "cache"))}
	return e.sliceTranscriptText(clip)
}
