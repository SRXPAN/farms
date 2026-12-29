package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/triage"
)

func (e *Engine) processPendingSources(ctx context.Context, bootID string, sum *RunSummary) error {
	ctx = db.Leased(ctx, bootID)
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourcePending), e.now())
	if err != nil || len(sources) == 0 {
		return err
	}
	manifestDir := filepath.Join(e.Root, "adapters", "ingestion", "yt_dlp")
	manifest, err := runner.LoadManifest(filepath.Join(manifestDir, "adapter.json"))
	if err != nil {
		return err
	}

	for _, src := range sources {
		if !e.sourceInScope(src.ID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		claimed, cErr := e.Store.ClaimJob(ctx, db.TableSources, src.ID, "PENDING", "DOWNLOADING", bootID, e.now())
		if cErr != nil || !claimed {
			continue
		}
		limit, lErr := e.Store.DonorLimit(ctx, src.ID, e.Config.IngestMaxSourceMinutes)
		if lErr != nil {
			limit = e.Config.IngestMaxSourceMinutes
		}
		workdir := filepath.Join(e.Root, "temp", src.ID)
		ingestPayload := map[string]any{
			"mode":               "ingest",
			"url":                src.URL,
			"max_height":         e.Config.IngestMaxHeight,
			"max_source_minutes": limit,
		}
		if potURL, potErr := e.Config.PotProviderURL(); potErr == nil && potURL != "" {
			ingestPayload["pot_provider_url"] = potURL
		}
		out, execErr := e.Runner.Execute(ctx, runner.Call{
			Manifest:   manifest,
			AdapterDir: manifestDir,
			Request: models.AdapterRequest{
				JobID:         src.ID,
				Stage:         models.StageIngestion,
				SchemaVersion: "1.1",
				Workdir:       workdir,
				Payload:       ingestPayload,
			},
		})
		if execErr != nil {
			code := out.CoreErr
			if code == "" {
				code = models.CoreErrTransient
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "DOWNLOADING", code, out.ErrorReason, e.now())
			continue
		}

		data := out.Result.Data
		title := strVal(data, "title")
		audioPath := strVal(data, "audio_path")
		mediaPath := strVal(data, "media_path")

		mediaInfo := e.inspectDownloadedMedia(ctx, data)
		passport, code, tErr := triage.ClassifyMedia(mediaInfo, limit)
		reason := ""
		if tErr != nil {
			reason = tErr.Error()
		} else if _, mErr := e.Recipes.MatchSourceType(passport.SourceType); mErr != nil {
			code, reason = models.CoreErrUnsupportedSource, unsupportedReason(passport)
		}
		triageBytes, _ := json.Marshal(passport)
		if reason != "" {
			// Keep title/duration/size/type visible in the UI even for rejected donors.
			if mErr := e.Store.UpdateSourceMeta(ctx, src.ID, title, passport.DurationSec, passport.EffectiveWidth,
				passport.EffectiveHeight, passport.SourceType, string(triageBytes), e.now()); mErr != nil {
				return mErr
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "DOWNLOADING", code, reason, e.now())
			continue
		}
		if uErr := e.Store.UpdateSourceTriage(
			ctx, src.ID, title, passport.DurationSec, passport.EffectiveWidth, passport.EffectiveHeight,
			passport.SourceType, string(triageBytes), audioPath, mediaPath, e.now(),
		); uErr != nil {
			return uErr
		}
		sum.SourcesProcessed++
	}
	return nil
}

func (e *Engine) processTriagedSources(ctx context.Context, bootID string, sum *RunSummary) error {
	ctx = db.Leased(ctx, bootID)
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourceTriaged), e.now())
	if err != nil || len(sources) == 0 {
		return err
	}
	whisperManifest, err := runner.LoadManifest(filepath.Join(e.Root, "adapters", "ingestion", "faster_whisper", "adapter.json"))
	if err != nil {
		return err
	}

	for _, src := range sources {
		if !e.sourceInScope(src.ID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		claimed, cErr := e.Store.ClaimJob(ctx, db.TableSources, src.ID, "TRIAGED", "TRANSCRIBING", bootID, e.now())
		if cErr != nil || !claimed {
			continue
		}

		txData, txPath, err := e.ensureTranscript(ctx, whisperManifest, src)
		if err != nil {
			// A file Whisper rejected (INVALID_MEDIA) is terminal; only real transient errors retry.
			code := models.CoreErrTransient
			var item adapterItemError
			if errors.As(err, &item) {
				code = item.code
			}
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", code, err.Error(), e.now())
			continue
		}

		var passport triage.Passport
		_ = json.Unmarshal([]byte(src.TriageJSON), &passport)
		recipe, rErr := e.Recipes.MatchSourceType(passport.SourceType)
		if rErr != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", models.CoreErrUnsupportedSource, rErr.Error(), e.now())
			continue
		}

		segs := make([]triage.TranscriptSegment, len(txData.Segments))
		for i, s := range txData.Segments {
			segs[i] = triage.TranscriptSegment{StartMs: s.StartMs, EndMs: s.EndMs, Text: s.Text, NoSpeechProb: s.NoSpeechProb}
		}
		updatedPassport, code, sErr := triage.EvaluateSpeech(passport, txData.Language, segs, recipe.MinWordsPerClip)
		// Persist the enriched passport (language, clean words, words/min) even on rejection, so
		// triage_json explains why a donor was accepted or refused.
		if pb, mErr := json.Marshal(updatedPassport); mErr == nil {
			if uErr := e.Store.UpdateSourcePassport(ctx, src.ID, string(pb), e.now()); uErr != nil {
				return uErr
			}
		}
		if sErr != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", code, sErr.Error(), e.now())
			continue
		}

		if fErr := e.fanoutSourceClips(ctx, src, recipe, updatedPassport, txData, txPath, sum); fErr != nil {
			e.llmFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", models.CoreErrTransient, fErr)
			continue
		}
		if aErr := e.Store.AdvanceStatus(ctx, db.TableSources, src.ID, "TRANSCRIBING", "CLIPPED", e.now()); aErr != nil {
			return aErr
		}
	}
	return nil
}

func (e *Engine) ensureTranscript(ctx context.Context, manifest models.AdapterManifest, src db.Source) (transcriptFile, string, error) {
	txPath := filepath.Join(e.Cache.RootDir, src.ID, "transcript.json")
	var tx transcriptFile
	if ok, _ := e.Cache.LoadTranscript(src.ID, &tx, func() error {
		if len(tx.Segments) == 0 {
			return errors.New("порожній транскрипт")
		}
		return nil
	}); ok {
		return tx, txPath, nil
	}

	audioInput := ""
	if src.AudioPath != nil && *src.AudioPath != "" {
		audioInput = *src.AudioPath
	} else if src.MediaPath != nil {
		audioInput = *src.MediaPath
	}

	err := e.whisper(ctx, manifest, models.AdapterRequest{
		JobID:         src.ID,
		Stage:         models.StageIngestion,
		SchemaVersion: "1.1",
		Workdir:       filepath.Join(e.Root, "temp", src.ID),
		Payload:       map[string]any{"model": "small"},
		Items: []models.AdapterRequestItem{
			{ItemID: src.ID, Payload: map[string]any{"source_id": src.ID, "audio_path": audioInput, "output_path": txPath}},
		},
	}, txPath, &tx)
	if err != nil {
		return tx, "", err
	}
	return tx, txPath, nil
}

// whisper recognizes the one file of a request with the configured backend and reads the answer.
func (e *Engine) whisper(ctx context.Context, manifest models.AdapterManifest, req models.AdapterRequest, path string, into any) error {
	whisperCfg, _ := e.Config.Whisper()
	out, execErr := e.Runner.ExecuteWhisper(ctx, runner.Call{
		Manifest: manifest, AdapterDir: filepath.Join(e.Root, "adapters", "ingestion", "faster_whisper"), Request: req,
	}, runner.WhisperOptions{
		Backend:     whisperCfg.Backend,
		AllowCUDA:   e.Hardware.EffectiveDevice == "cuda",
		BinaryPath:  whisperCfg.Binary,
		ModelPath:   whisperCfg.ModelPath,
		ModelSHA256: whisperCfg.PinnedModelSHA256(e.Root),
		ProjectRoot: e.Root,
	})
	if execErr != nil {
		return errWithReason("faster-whisper", execErr, out.ErrorReason)
	}
	if err := itemFailure(out, req.Items[0].ItemID); err != nil {
		return err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}
