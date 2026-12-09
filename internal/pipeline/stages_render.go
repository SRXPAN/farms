package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/outbox"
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

	for _, v := range vars {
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
		payload := map[string]any{
			"input_video":      *clip.ClipPath,
			"transcript_path":  txPath,
			"hook_text":        capOut.HookText,
			"clip_offset_ms":   clip.StartMs,
			"duration_sec":     float64(clip.EndMs-clip.StartMs) / 1000.0,
			"ffmpeg_encoder":   e.Config.FFMPEGEncoder,
			"detected_encoder": e.Hardware.VideoEncoder,
			"project_root":     e.Root,
		}
		if strings.HasSuffix(strings.ToLower(*clip.ClipPath), "source.mp4") {
			payload["start_ms"] = clip.StartMs
			payload["end_ms"] = clip.EndMs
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
		if sErr := e.Store.SaveVariantRender(
			ctx, v.ID, strVal(out.Result.Data, "video_path"), strVal(out.Result.Data, "cover_path"),
			float64(clip.EndMs-clip.StartMs)/1000.0, e.now(),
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
		claimed, clErr := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "RENDERED", "VALIDATING", bootID, e.now())
		if clErr != nil || !claimed {
			continue
		}
		vidPath := ""
		if v.VideoPath != nil {
			vidPath = *v.VideoPath
		}
		if _, vErr := validator.ValidateVideo(ctx, e.runCmd, vidPath, e.ValidatorOpts); vErr != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "VALIDATING", models.CoreErrInvalidMedia, vErr.Error(), e.now())
			continue
		}
		brand, _ := e.Store.GetBrandByID(ctx, v.BrandID)
		if _, cErr := e.Store.CompleteVariantValidation(ctx, v.ID, brand.AutoApprove, e.now()); cErr != nil {
			return cErr
		}
	}
	return nil
}

func (e *Engine) scheduleAndExportReady(ctx context.Context, sum *RunSummary) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantReady), e.now())
	if err != nil {
		return err
	}
	for brandIdx, v := range vars {
		accounts, _ := e.Store.ListAccounts(ctx, v.BrandID)
		brand, _ := e.Store.GetBrandByID(ctx, v.BrandID)
		var capOut captionLLMOutput
		_ = json.Unmarshal([]byte(v.ScriptJSON), &capOut)

		platIdx := 0
		for _, acc := range accounts {
			if acc.ExecutionMode != "manual_outbox" || acc.AccountStatus != string(models.AccountActive) {
				continue
			}
			dayCounts, _ := e.Store.AccountScheduledCountsByLocalDate(ctx, acc.ID, brand.TargetTimezone)
			sched, sErr := orchestrator.ComputeScheduleSlot(orchestrator.ScheduleInput{
				Now: e.now(), TargetTimezone: brand.TargetTimezone,
				WindowStart: acc.PostingWindowStart, WindowEnd: acc.PostingWindowEnd,
				MaxPostsPerDay: acc.MaxPostsPerDay, BrandOrderIndex: brandIdx, PlatformOrderIndex: platIdx,
				MaxBrandsPerDay: 2, JitterMin: e.Config.JitterMinMinutes, JitterMax: e.Config.JitterMaxMinutes,
				ExistingDayCounts: dayCounts,
			}, nil)
			if sErr != nil {
				return sErr
			}
			_, _, _ = e.Store.CreateOrGetPublication(ctx, db.Publication{
				VariantID: v.ID, AccountID: acc.ID, Platform: acc.Platform,
				CaptionText: capOut.CaptionText, ScheduledAt: db.FormatTime(sched),
			}, e.now())
			platIdx++
		}
	}

	duePubs, err := e.Store.ListOutboxPublications(ctx, string(models.PubScheduled))
	if err != nil {
		return err
	}
	for _, pub := range duePubs {
		if _, err := outbox.ExportPackage(e.Root, pub, false); err != nil {
			return err
		}
		if err := e.Store.MarkPublicationExported(ctx, pub.ID, e.now()); err != nil {
			return err
		}
		sum.PublicationsExported++
	}
	return nil
}
