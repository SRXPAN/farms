package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/triage"
)

func (e *Engine) processPendingSources(ctx context.Context, bootID string, sum *RunSummary) error {
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourcePending), e.now())
	if err != nil {
		return err
	}
	manifestDir := filepath.Join(e.Root, "adapters", "ingestion", "yt_dlp")
	manifest, err := runner.LoadManifest(filepath.Join(manifestDir, "adapter.json"))
	if err != nil {
		return err
	}

	for _, src := range sources {
		claimed, cErr := e.Store.ClaimJob(ctx, db.TableSources, src.ID, "PENDING", "DOWNLOADING", bootID, e.now())
		if cErr != nil || !claimed {
			continue
		}
		workdir := filepath.Join(e.Root, "temp", src.ID)
		out, execErr := e.Runner.Execute(ctx, runner.Call{
			Manifest:   manifest,
			AdapterDir: manifestDir,
			Request: models.AdapterRequest{
				JobID:         src.ID,
				Stage:         models.StageIngestion,
				SchemaVersion: "1.1",
				Workdir:       workdir,
				Payload: map[string]any{
					"mode":               "ingest",
					"url":                src.URL,
					"max_height":         e.Config.IngestMaxHeight,
					"max_source_minutes": e.Config.IngestMaxSourceMinutes,
				},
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
		probePath := strVal(data, "probe_path")

		var mediaInfo triage.MediaInfo
		probeTarget := mediaPath
		if probeTarget == "" {
			probeTarget = probePath
		}
		if probeTarget != "" {
			if probed, pErr := triage.ProbeVideoFile(ctx, e.runCmd, probeTarget); pErr == nil {
				mediaInfo = probed
			}
			if cw, ch, cErr := triage.DetectActiveCrop(ctx, e.runCmd, probeTarget, floatVal(data, "duration_sec")); cErr == nil {
				mediaInfo.CropWidth, mediaInfo.CropHeight = cw, ch
			}
		}
		if mediaInfo.Width == 0 {
			mediaInfo.Width = intVal(data, "width")
			mediaInfo.Height = intVal(data, "height")
			mediaInfo.DurationSec = floatVal(data, "duration_sec")
			mediaInfo.HasAudio = true
		}

		passport, code, tErr := triage.ClassifyMedia(mediaInfo, e.Config.IngestMaxSourceMinutes)
		if tErr == nil {
			if _, mErr := e.Recipes.MatchSourceType(passport.SourceType); mErr != nil {
				code = models.CoreErrUnsupportedSource
				tErr = mErr
			}
		}
		if tErr != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "DOWNLOADING", code, tErr.Error(), e.now())
			continue
		}
		triageBytes, _ := json.Marshal(passport)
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
	sources, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourceTriaged), e.now())
	if err != nil {
		return err
	}
	whisperManifest, err := runner.LoadManifest(filepath.Join(e.Root, "adapters", "ingestion", "faster_whisper", "adapter.json"))
	if err != nil {
		return err
	}

	for _, src := range sources {
		claimed, cErr := e.Store.ClaimJob(ctx, db.TableSources, src.ID, "TRIAGED", "TRANSCRIBING", bootID, e.now())
		if cErr != nil || !claimed {
			continue
		}

		txData, txPath, err := e.ensureTranscript(ctx, whisperManifest, src)
		if err != nil {
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", models.CoreErrTransient, err.Error(), e.now())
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
			_, _ = e.Store.RecordFailure(ctx, db.TableSources, src.ID, "TRANSCRIBING", models.CoreErrTransient, fErr.Error(), e.now())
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

	out, execErr := e.Runner.ExecuteWithCPUFallback(ctx, runner.Call{
		Manifest:   manifest,
		AdapterDir: filepath.Join(e.Root, "adapters", "ingestion", "faster_whisper"),
		Request: models.AdapterRequest{
			JobID:         src.ID,
			Stage:         models.StageIngestion,
			SchemaVersion: "1.1",
			Workdir:       filepath.Join(e.Root, "temp", src.ID),
			Payload:       map[string]any{"model": "small"},
			Items: []models.AdapterRequestItem{
				{ItemID: src.ID, Payload: map[string]any{"source_id": src.ID, "audio_path": audioInput, "output_path": txPath}},
			},
		},
	}, e.Hardware.EffectiveDevice == "cuda")
	if execErr != nil {
		return tx, "", fmt.Errorf("faster-whisper: %w (%s)", execErr, out.ErrorReason)
	}
	raw, err := os.ReadFile(txPath)
	if err != nil {
		return tx, "", err
	}
	if err := json.Unmarshal(raw, &tx); err != nil {
		return tx, "", err
	}
	return tx, txPath, nil
}
