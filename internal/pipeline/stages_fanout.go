package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/triage"
)

func (e *Engine) refanoutClippedSources(ctx context.Context) error {
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourceClipped), e.now())
	if err != nil {
		return err
	}
	for _, src := range sources {
		if src.SourceType == nil {
			continue
		}
		recipe, rErr := e.Recipes.MatchSourceType(*src.SourceType)
		if rErr != nil {
			continue
		}
		var tx transcriptFile
		txPath := filepath.Join(e.Cache.RootDir, src.ID, "transcript.json")
		ok, _ := e.Cache.LoadTranscript(src.ID, &tx, nil)
		if !ok {
			continue
		}
		var passport triage.Passport
		_ = json.Unmarshal([]byte(src.TriageJSON), &passport)
		_ = e.fanoutSourceClips(ctx, src, recipe, passport, tx, txPath)
	}
	return nil
}

func (e *Engine) fanoutSourceClips(
	ctx context.Context,
	src db.Source,
	recipe recipes.Recipe,
	passport triage.Passport,
	tx transcriptFile,
	txPath string,
) error {
	brands, err := e.Store.ListBrands(ctx)
	if err != nil {
		return err
	}
	var activeBrandIDs []string
	var brandSummary string
	for _, b := range brands {
		if b.Status != "ACTIVE" {
			continue
		}
		activeBrandIDs = append(activeBrandIDs, b.ID)
		brandSummary += fmt.Sprintf("- %s (%s, %s): %s\n", b.ID, b.Name, b.Language, b.Niche)
	}
	if len(activeBrandIDs) == 0 {
		return nil
	}

	clips, err := e.Store.ListClipsBySource(ctx, src.ID)
	if err != nil {
		return err
	}
	existingVars, err := e.Store.ListVariantsBySource(ctx, src.ID)
	if err != nil {
		return err
	}

	toSlots := func(list []db.SourceClip) []recipes.ClipSlot {
		slots := make([]recipes.ClipSlot, len(list))
		for i, c := range list {
			slots[i] = recipes.ClipSlot{ClipID: c.ID}
		}
		return slots
	}
	pairs := make([]recipes.VariantPair, len(existingVars))
	for i, v := range existingVars {
		pairs[i] = recipes.VariantPair{ClipID: v.ClipID, BrandID: v.BrandID}
	}

	plan := recipes.PlanFanout(recipe, toSlots(clips), pairs, activeBrandIDs)
	if plan.AdditionalClipsNeeded > 0 {
		prompt, pErr := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "extract_clips")
		if pErr != nil {
			return pErr
		}
		clipCount := max(plan.AdditionalClipsNeeded, min(len(activeBrandIDs)+2, 5))
		extracted, _, gErr := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{
			SourceID: src.ID,
			Prompt:   prompt,
			Vars: map[string]string{
				"clip_count":      fmt.Sprintf("%d", clipCount),
				"clip_min_sec":    fmt.Sprintf("%d", max(15, recipe.ClipMinDurationSec)),
				"clip_max_sec":    fmt.Sprintf("%d", max(60, recipe.ClipMaxDurationSec)),
				"min_words":       fmt.Sprintf("%d", max(30, recipe.MinWordsPerClip)),
				"brands_context":  brandSummary,
				"excluded_ranges": formatExcludedRanges(clips),
				"transcript":      formatTranscriptLines(tx),
			},
		}, func(res extractClipsResult) (extractClipsResult, error) {
			if len(res.Clips) == 0 {
				return res, errors.New("LLM не повернув жодного кліпу")
			}
			for _, c := range res.Clips {
				if c.EndMs <= c.StartMs || (c.EndMs-c.StartMs) < 15000 || (c.EndMs-c.StartMs) > 65000 {
					return res, fmt.Errorf("некоректна тривалість кліпу [%d..%d]", c.StartMs, c.EndMs)
				}
			}
			return res, nil
		})
		if gErr != nil {
			return gErr
		}
		for _, spec := range extracted.Clips {
			tp := txPath
			hs := spec.HookScore
			if _, _, cErr := e.Store.CreateOrGetClip(ctx, db.SourceClip{
				SourceID: src.ID, StartMs: spec.StartMs, EndMs: spec.EndMs,
				RecipeID: recipe.RecipeID, TranscriptPath: &tp, HookScore: &hs,
			}, e.now()); cErr != nil {
				return cErr
			}
		}
		clips, err = e.Store.ListClipsBySource(ctx, src.ID)
		if err != nil {
			return err
		}
		plan = recipes.PlanFanout(recipe, toSlots(clips), pairs, activeBrandIDs)
	}

	lang := passport.Language
	if lang == "" {
		lang = "en-US"
	}
	for _, assign := range plan.Assignments {
		b, bErr := e.Store.GetBrandByID(ctx, assign.BrandID)
		vLang := lang
		if bErr == nil && b.Language != "" {
			vLang = b.Language
		}
		if _, _, vErr := e.Store.CreateOrGetVariant(ctx, db.Variant{
			ClipID: assign.ClipID, BrandID: assign.BrandID, RecipeID: recipe.RecipeID,
			Language: vLang, TemplateID: b.TemplateID,
		}, e.now()); vErr != nil {
			return vErr
		}
	}
	return nil
}

func (e *Engine) processPendingClips(ctx context.Context, bootID string, sum *RunSummary) error {
	clips, err := e.Store.ListClipsByStatus(ctx, string(models.ClipPending), e.now())
	if err != nil {
		return err
	}
	ytDir := filepath.Join(e.Root, "adapters", "ingestion", "yt_dlp")
	ytManifest, err := runner.LoadManifest(filepath.Join(ytDir, "adapter.json"))
	if err != nil {
		return err
	}
	sourcesMap := e.loadSourceMap(ctx)

	for _, c := range clips {
		claimed, cErr := e.Store.ClaimJob(ctx, db.TableSourceClips, c.ID, "PENDING", "CUTTING", bootID, e.now())
		if cErr != nil || !claimed {
			continue
		}
		src := sourcesMap[c.SourceID]
		txPath := filepath.Join(e.Cache.RootDir, c.SourceID, "transcript.json")
		if src.MediaPath != nil && *src.MediaPath != "" {
			if uErr := e.Store.UpdateClipReady(ctx, c.ID, *src.MediaPath, txPath, e.now()); uErr != nil {
				return uErr
			}
			sum.ClipsReady++
			continue
		}

		workdir := filepath.Join(e.Root, "temp", c.SourceID, c.ID)
		out, execErr := e.Runner.Execute(ctx, runner.Call{
			Manifest:   ytManifest,
			AdapterDir: ytDir,
			Request: models.AdapterRequest{
				JobID: c.SourceID, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: workdir,
				Payload: map[string]any{
					"mode": "cut_section", "url": src.URL, "clip_id": c.ID,
					"start_ms": c.StartMs, "end_ms": c.EndMs, "max_height": e.Config.IngestMaxHeight,
				},
			},
		})
		if execErr != nil {
			code := out.CoreErr
			if code == "" {
				code = models.CoreErrTransient
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableSourceClips, c.ID, "CUTTING", code, out.ErrorReason, e.now())
			continue
		}
		clipPath := strVal(out.Result.Data, "clip_path")
		if clipPath == "" {
			_, _ = e.Store.RecordFailure(ctx, db.TableSourceClips, c.ID, "CUTTING", models.CoreErrInvalidMedia, "адаптер не повернув clip_path", e.now())
			continue
		}
		if uErr := e.Store.UpdateClipReady(ctx, c.ID, clipPath, txPath, e.now()); uErr != nil {
			return uErr
		}
		sum.ClipsReady++
	}
	return nil
}
