package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/validator"
)

type captionLLMOutput struct {
	HookText    string   `json:"hook_text"`
	CaptionText string   `json:"caption_text"`
	Hashtags    []string `json:"hashtags"`
}

func (e *Engine) processPendingVariants(ctx context.Context, bootID string) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantPending), e.now())
	if err != nil {
		return err
	}
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "caption")
	if err != nil {
		return err
	}

	for _, v := range vars {
		if !e.inScope(v.ID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		clip, cErr := e.Store.GetClip(ctx, v.ClipID)
		if cErr != nil || clip.Status != string(models.ClipReady) {
			continue
		}
		claimed, clErr := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "PENDING", "MUTATING", bootID, e.now())
		if clErr != nil || !claimed {
			continue
		}
		brand, _ := e.Store.GetBrandByID(ctx, v.BrandID)
		ctaMode, ctaText := resolveBrandCTA(ctx, e.Store, brand)
		clipText := e.sliceTranscriptText(clip)

		capOut, _, gErr := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{
			SourceID: clip.SourceID,
			Prompt:   prompt,
			Vars: map[string]string{
				"language": v.Language, "brand_name": brand.Name, "niche": brand.Niche,
				"persona_prompt": brand.PersonaPrompt, "cta_mode": ctaMode, "cta_text": ctaText,
				"clip_transcript": clipText,
			},
		}, func(res captionLLMOutput) (captionLLMOutput, error) {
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
		if gErr != nil {
			code := models.CoreErrTransient
			if errors.Is(gErr, sanity.ErrContentRejected) {
				code = models.CoreErrContentRejected
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "MUTATING", code, gErr.Error(), e.now())
			continue
		}
		scriptRaw, _ := json.Marshal(capOut)
		if sErr := e.Store.SaveVariantMutation(ctx, v.ID, "llm_hook", string(scriptRaw), e.now()); sErr != nil {
			return sErr
		}
	}
	if len(vars) > 0 && e.LLM != nil {
		_ = e.LLM.UnloadOllama(ctx)
	}
	return nil
}

func resolveBrandCTA(ctx context.Context, store *db.Store, brand db.Brand) (mode, text string) {
	mode, text = "bio_link", brand.CTAText
	accs, err := store.ListAccounts(ctx, brand.ID)
	if err != nil {
		return mode, text
	}
	for _, a := range accs {
		if a.AccountStatus != string(models.AccountBanned) {
			if a.CTAMode != "" {
				mode = a.CTAMode
			}
			if a.CTATextOverride != nil && *a.CTATextOverride != "" {
				text = *a.CTATextOverride
			}
			break
		}
	}
	return mode, text
}

func (e *Engine) processMutatedVariants(ctx context.Context, bootID string, sum *RunSummary) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantMutated), e.now())
	if err != nil {
		return err
	}
	renderDir := filepath.Join(e.Root, "adapters", "renderer", "ffmpeg_stable_ts")
	renderManifest, err := runner.LoadManifest(filepath.Join(renderDir, "adapter.json"))
	if err != nil {
		return err
	}
	sourcesMap := e.loadSourceMap(ctx)

	for _, v := range vars {
		if !e.inScope(v.ID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		if v.RecipeID == db.TopicRecipeID { // Topic Autopilot: TTS + multi_scene montage
			e.renderTopicVariant(ctx, bootID, v, sum)
			continue
		}
		clip, cErr := e.Store.GetClip(ctx, v.ClipID)
		if cErr != nil || clip.ClipPath == nil || *clip.ClipPath == "" {
			continue
		}
		claimed, clErr := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "MUTATED", "RENDERING", bootID, e.now())
		if clErr != nil || !claimed {
			continue
		}

		var capOut captionLLMOutput
		_ = json.Unmarshal([]byte(v.ScriptJSON), &capOut)
		txPath := ""
		if clip.TranscriptPath != nil {
			txPath = *clip.TranscriptPath
		}
		win := clipRenderWindow(clip, sourcesMap[clip.SourceID])
		payload := map[string]any{
			"input_video":      *clip.ClipPath,
			"transcript_path":  txPath,
			"hook_text":        capOut.HookText,
			"start_ms":         win.StartMs,
			"end_ms":           win.EndMs,
			"input_offset_ms":  win.InputOffsetMs,
			"clip_offset_ms":   win.StartMs,
			"duration_sec":     win.DurationSec(),
			"ffmpeg_encoder":   e.Config.FFMPEGEncoder,
			"detected_encoder": e.Hardware.VideoEncoder,
			"project_root":     e.Root,
		}
		bID := v.BrandID
		out, execErr := e.Runner.Execute(ctx, runner.Call{
			Manifest:   renderManifest,
			AdapterDir: renderDir,
			Locks:      []orchestrator.LockKey{orchestrator.CPURenderLock()},
			Request: models.AdapterRequest{
				JobID: clip.SourceID, Stage: models.StageRenderer, SchemaVersion: "1.1",
				Workdir: filepath.Join(e.Root, "temp", clip.SourceID, v.ID), BrandID: &bID, Payload: payload,
			},
		})
		if execErr != nil {
			code := out.CoreErr
			if code == "" {
				code = models.CoreErrTransient
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "RENDERING", code, out.ErrorReason, e.now())
			continue
		}
		renderedDur := floatVal(out.Result.Data, "duration_sec")
		if renderedDur <= 0 {
			renderedDur = win.DurationSec()
		}
		if sErr := e.Store.SaveVariantRender(
			ctx, v.ID, strVal(out.Result.Data, "video_path"), strVal(out.Result.Data, "cover_path"),
			renderedDur, e.now(),
		); sErr != nil {
			return sErr
		}
		sum.VariantsRendered++
	}
	return nil
}

func (e *Engine) processRenderedVariants(ctx context.Context, bootID string) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantRendered), e.now())
	if err != nil {
		return err
	}
	for _, v := range vars {
		if !e.inScope(v.ID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		claimed, clErr := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "RENDERED", "VALIDATING", bootID, e.now())
		if clErr != nil || !claimed {
			continue
		}
		vidPath := ""
		if v.VideoPath != nil {
			vidPath = *v.VideoPath
		}
		rep, vErr := validator.ValidateVideo(ctx, e.runCmd, vidPath, e.ValidatorOpts)
		if vErr != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "VALIDATING", models.CoreErrInvalidMedia, vErr.Error(), e.now())
			continue
		}
		// meta.json must report the real file length measured by ffprobe, not the clip bounds.
		if dErr := e.Store.RecordVariantDuration(ctx, v.ID, rep.DurationSec, e.now()); dErr != nil {
			return dErr
		}
		brand, _ := e.Store.GetBrandByID(ctx, v.BrandID)
		if _, cErr := e.Store.CompleteVariantValidation(ctx, v.ID, brand.AutoApprove, e.now()); cErr != nil {
			return cErr
		}
	}
	return nil
}
