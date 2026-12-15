package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/runner"
)

// ScoutResult summarizes one footage scout + Vision tagging job.
type ScoutResult struct {
	Videos     int      `json:"videos"`
	ShotsAdded int      `json:"shots_added"`
	Clean      int      `json:"clean"`
	Rejected   int      `json:"rejected"`
	Untagged   int      `json:"untagged"`
	Warnings   []string `json:"warnings,omitempty"`
}

type scoutShot struct {
	N           int    `json:"n"`
	FilePath    string `json:"file_path"`
	ThumbPath   string `json:"thumb_path"`
	DurationMs  int64  `json:"duration_ms"`
	SourceURL   string `json:"source_url"`
	SourceTitle string `json:"source_title"`
}

type scoutSheet struct {
	Path   string `json:"path"`
	FirstN int    `json:"first_n"`
	Count  int    `json:"count"`
}

type scoutData struct {
	Videos []map[string]any `json:"videos"`
	Shots  []scoutShot      `json:"shots"`
	Sheets []scoutSheet     `json:"sheets"`
}

// ScoutTopic finds clean footage for a topic, cuts silent 2–5 s shots (intro/outro dropped) and tags
// them with Gemini Vision. Runs under data/factory.lock like a pipeline pass.
func ScoutTopic(ctx context.Context, o PassOptions, topicID string) (ScoutResult, error) {
	var res ScoutResult
	err := withLockedEngine(ctx, o, func(eng *Engine, _ string) error {
		var sErr error
		res, sErr = eng.scoutTopic(ctx, topicID)
		return sErr
	})
	return res, err
}

func (e *Engine) scoutTopic(ctx context.Context, topicID string) (ScoutResult, error) {
	var res ScoutResult
	t, err := e.Store.GetTopic(ctx, topicID)
	if err != nil {
		return res, err
	}
	existing, err := e.Store.ListTopicShots(ctx, t.ID)
	if err != nil {
		return res, err
	}
	known, err := e.knownVideos(ctx, t.ID, existing)
	if err != nil {
		return res, err
	}
	mods, perQuery := scoutQuery(t.SearchModifiers, t.ScoutRound)
	if err := e.Store.SetTopicStatus(ctx, t.ID, db.TopicScouting, "", e.now()); err != nil {
		return res, err
	}

	dir := filepath.Join(e.Root, "adapters", "ingestion", "footage_scout")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return res, err
	}
	out, execErr := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: t.ID, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: filepath.Join(e.Root, "temp", t.ID, "scout"),
		Payload: map[string]any{
			"query": t.Query, "modifiers": mods, "exclude_urls": known, "start_n": len(existing) + 1,
			"shots_dir": filepath.Join(e.Root, "data", "assets", "topics", t.ID, "shots"), "project_root": e.Root,
			"max_height": e.Config.IngestMaxHeight, "per_query": perQuery, "max_videos": 3, "min_video_sec": 20, "max_video_sec": 900,
			"head_skip_sec": 12, "tail_skip_sec": 12, "shot_min_sec": 2, "shot_max_sec": 5, "max_shots_per_video": 24,
		},
	}})
	if execErr != nil {
		reason := strings.TrimSpace(out.ErrorReason)
		if reason == "" {
			reason = execErr.Error()
		}
		if out.CoreErr == models.CoreErrInvalidMedia {
			var tried scoutData
			if out.Result != nil {
				raw, _ := json.Marshal(out.Result.Data)
				_ = json.Unmarshal(raw, &tried)
			}
			return e.finishEmptySearch(ctx, t.ID, reason, videoURLs(tried.Videos), len(existing) > 0)
		}
		_ = e.Store.SetTopicStatus(ctx, t.ID, db.TopicFailed, reason, e.now())
		return res, fmt.Errorf("footage scout: %s", reason)
	}
	var data scoutData
	raw, _ := json.Marshal(out.Result.Data)
	if err := json.Unmarshal(raw, &data); err != nil {
		return res, fmt.Errorf("некоректна відповідь footage scout: %w", err)
	}

	rows := make([]db.TopicShot, len(data.Shots))
	for i, s := range data.Shots {
		rows[i] = db.TopicShot{SourceURL: s.SourceURL, SourceTitle: s.SourceTitle, FilePath: s.FilePath,
			ThumbPath: s.ThumbPath, DurationMs: s.DurationMs}
	}
	inserted, err := e.Store.InsertTopicShots(ctx, t.ID, rows, e.now())
	if err != nil {
		return res, err
	}
	if err := e.Store.RememberFootage(ctx, t.ID, videoURLs(data.Videos), e.now()); err != nil {
		return res, err
	}
	nToID := make(map[int]string, len(inserted))
	for i, sh := range inserted {
		nToID[data.Shots[i].N] = sh.ID
	}
	res.Videos, res.ShotsAdded = len(data.Videos), len(inserted)
	res.Clean, res.Rejected, res.Warnings = e.tagShotSheets(ctx, t, data.Sheets, nToID)
	res.Untagged = res.ShotsAdded - res.Clean - res.Rejected
	return res, e.Store.SetTopicStatus(ctx, t.ID, db.TopicReady, "", e.now())
}

type visionShot struct {
	N       int      `json:"n"`
	Tags    []string `json:"tags"`
	IsClean bool     `json:"is_clean"`
}

type visionResult struct {
	Shots []visionShot `json:"shots"`
}

func validateVision(r visionResult, first, last int) error {
	if len(r.Shots) == 0 {
		return fmt.Errorf("Vision не повернув жодного шоту")
	}
	for _, s := range r.Shots {
		if s.N < first || s.N > last {
			return fmt.Errorf("номер шоту %d поза сіткою %d..%d", s.N, first, last)
		}
	}
	return nil
}

// tagShotSheets sends each contact sheet to the cloud Vision model (never to a text-only fallback).
// A failed sheet leaves its shots untagged; the user can still mark them good/bad in the gallery.
func (e *Engine) tagShotSheets(ctx context.Context, t db.Topic, sheets []scoutSheet, nToID map[int]string) (clean, rejected int, warnings []string) {
	prompt, err := llm.LoadPrompt(filepath.Join(e.Root, "config", "prompts"), "topic_vision_tag")
	if err != nil {
		return 0, 0, []string{err.Error()}
	}
	for _, sh := range sheets {
		first, last := sh.FirstN, sh.FirstN+sh.Count-1
		img, iErr := llm.ImageFromFile(sh.Path)
		if iErr != nil {
			warnings = append(warnings, iErr.Error())
			continue
		}
		res, _, vErr := llm.CompleteJSON(ctx, e.LLM, llm.GenerateRequest{
			SourceID: t.ID, Prompt: prompt, Images: []llm.Image{img},
			Vars: map[string]string{"topic": t.Query, "first_n": fmt.Sprint(first), "last_n": fmt.Sprint(last)},
		}, func(r visionResult) (visionResult, error) { return r, validateVision(r, first, last) })
		if vErr != nil {
			warnings = append(warnings, fmt.Sprintf("Vision не розмітив шоти %d..%d (%v) — позначте їх вручну в галереї", first, last, vErr))
			continue
		}
		var verdicts []db.ShotVerdict
		for _, s := range res.Shots {
			if id, ok := nToID[s.N]; ok {
				verdicts = append(verdicts, db.ShotVerdict{ShotID: id, Tags: cleanTags(s.Tags), IsClean: s.IsClean})
				if s.IsClean {
					clean++
				} else {
					rejected++
				}
			}
		}
		if aErr := e.Store.ApplyShotVerdicts(ctx, verdicts); aErr != nil {
			warnings = append(warnings, aErr.Error())
		}
	}
	return clean, rejected, warnings
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, 6)
	for _, tag := range tags {
		if tag = strings.ToLower(strings.TrimSpace(tag)); tag != "" && len(tag) <= 32 && len(out) < 6 {
			out = append(out, tag)
		}
	}
	return out
}
