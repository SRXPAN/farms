package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/triage"
)

// refanoutClippedSources tops up variants for brands added after a donor was clipped. Per-source
// failures are logged and reported in the summary (never silently dropped) without blocking the
// rest of the run; only a failure to read the queue aborts.
func (e *Engine) refanoutClippedSources(ctx context.Context, sum *RunSummary) error {
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourceClipped), e.now())
	if err != nil {
		return err
	}
	for _, src := range sources {
		if !e.sourceInScope(src.ID) || src.SourceType == nil || src.OriginPlatform == db.TopicOrigin { // topic sources have no donor transcript
			continue
		}
		recipe, rErr := e.Recipes.MatchSourceType(*src.SourceType)
		if rErr != nil {
			e.warn(sum, "re-fanout: рецепт для донора не знайдено", "source_id", src.ID, "err", rErr)
			continue
		}
		var tx transcriptFile
		txPath := filepath.Join(e.Cache.RootDir, src.ID, "transcript.json")
		if ok, _ := e.Cache.LoadTranscript(src.ID, &tx, nil); !ok {
			e.warn(sum, "re-fanout: закешований транскрипт відсутній", "source_id", src.ID)
			continue
		}
		var passport triage.Passport
		_ = json.Unmarshal([]byte(src.TriageJSON), &passport)
		if passport.Language == "" {
			passport.Language = tx.Language
		}
		if fErr := e.fanoutSourceClips(ctx, src, recipe, passport, tx, txPath, sum); fErr != nil {
			e.warn(sum, "re-fanout не вдався", "source_id", src.ID, "err", fErr)
		}
	}
	return nil
}

// matchingBrands returns ACTIVE brands whose language matches the donor language (Phase 2: clips
// keep the donor's speech and subtitles, so only same-language brands may receive them).
func matchingBrands(brands []db.Brand, donorLang string) (matched []db.Brand, skipped []string) {
	want := sanity.NormalizeLang(donorLang)
	for _, b := range brands {
		if b.Status != "ACTIVE" {
			continue
		}
		if want != "" && sanity.NormalizeLang(b.Language) != want {
			skipped = append(skipped, b.ID)
			continue
		}
		matched = append(matched, b)
	}
	return matched, skipped
}

func (e *Engine) fanoutSourceClips(
	ctx context.Context,
	src db.Source,
	recipe recipes.Recipe,
	passport triage.Passport,
	tx transcriptFile,
	txPath string,
	sum *RunSummary,
) error {
	brands, err := e.Store.ListBrands(ctx)
	if err != nil {
		return err
	}
	if e.subscriptions == nil {
		if e.subscriptions, err = e.Store.Subscriptions(ctx); err != nil {
			return err
		}
	}
	if allowed := e.subscriptions[src.ID]; allowed != nil {
		filtered := brands[:0]
		for _, b := range brands {
			if allowed[b.ID] {
				filtered = append(filtered, b)
			}
		}
		brands = filtered
	}
	if e.brand != "" { // the other brands get theirs in their own pass
		brands = slices.DeleteFunc(brands, func(b db.Brand) bool { return b.ID != e.brand })
	}
	matched, skipped := matchingBrands(brands, passport.Language)
	if len(skipped) > 0 {
		e.warn(sum, "бренди пропущено: мова не збігається з мовою донора",
			"source_id", src.ID, "donor_lang", passport.Language, "brands", strings.Join(skipped, ","))
	}
	if len(matched) == 0 {
		return nil
	}
	var activeBrandIDs []string
	var brandSummary string
	byID := map[string]db.Brand{}
	for _, b := range matched {
		if err := e.checkLanguage(b.Language, "", false); err != nil {
			e.warn(sum, "пропущено бренд", "brand", b.ID, "err", err)
			continue
		}
		byID[b.ID] = b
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
	removed, err := e.Store.RemovedVideos(ctx, src.ID)
	if err != nil {
		return err
	}
	for _, r := range removed { // a deleted video counts as made
		pairs = append(pairs, recipes.VariantPair{ClipID: r[0], BrandID: r[1]})
	}

	plan := recipes.PlanFanout(recipe, toSlots(clips), pairs, activeBrandIDs)
	if plan.AdditionalClipsNeeded > 0 {
		prompt, pErr := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "extract_clips")
		if pErr != nil {
			return pErr
		}
		bounds := e.clipBoundsFor(recipe)
		task := beginScript(e.Store, e.donorJob(ctx, src.ID, ScriptFragments, "", activeBrandIDs...))
		defer task.end()
		clipCount := max(plan.AdditionalClipsNeeded, min(len(activeBrandIDs)+2, 5))
		extracted, _, gErr := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{Brands: activeBrandIDs,
			SourceID: src.ID,
			Prompt:   prompt,
			Vars: map[string]string{
				"clip_count":      fmt.Sprintf("%d", clipCount),
				"clip_min_sec":    fmt.Sprintf("%d", bounds.PromptMinSec),
				"clip_max_sec":    fmt.Sprintf("%d", bounds.MaxSec),
				"min_words":       fmt.Sprintf("%d", max(30, recipe.MinWordsPerClip)),
				"brands_context":  brandSummary,
				"excluded_ranges": formatExcludedRanges(clips),
				"transcript":      formatTranscriptLines(tx),
			},
		}, func(res extractClipsResult) (extractClipsResult, error) {
			return res, validateExtractedClips(res, bounds)
		})
		task.end()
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
		b := byID[assign.BrandID]
		vLang := lang
		if b.Language != "" {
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
	ctx = db.Leased(ctx, bootID)
	clips, err := e.Store.ListClipsByStatus(ctx, string(models.ClipPending), e.now())
	if err != nil || len(clips) == 0 {
		return err
	}
	ytDir := filepath.Join(e.Root, "adapters", "ingestion", "yt_dlp")
	ytManifest, err := runner.LoadManifest(filepath.Join(ytDir, "adapter.json"))
	if err != nil {
		return err
	}
	sourcesMap := e.loadSourceMap(ctx)

	for _, c := range clips {
		if !e.sourceInScope(c.SourceID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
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
					"pad_ms": cutPadMs, // must match clipRenderWindow: the cut file starts at max(0, start-pad)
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
