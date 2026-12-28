package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/research"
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
	TextHint    *db.ShotTextHint `json:"text_hint"`
	N           int              `json:"n"`
	FilePath    string           `json:"file_path"`
	ThumbPath   string           `json:"thumb_path"`
	DurationMs  int64            `json:"duration_ms"`
	SourceURL   string           `json:"source_url"`
	SourceTitle string           `json:"source_title"`
	Author      string           `json:"author"`
	License     string           `json:"license_terms"`
	TakenAt     string           `json:"taken_at"`
	DHash       string           `json:"dhash"`
	PHash       string           `json:"phash"`
}

type scoutData struct {
	TextWarning string           `json:"text_warning"`
	Sources     []string         `json:"source_warnings"`
	Videos      []map[string]any `json:"videos"`
	Shots       []scoutShot      `json:"shots"`
	Sheets      []db.VisionSheet `json:"sheets"`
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
	t, err := e.Store.GetTopic(ctx, topicID)
	if err != nil {
		return ScoutResult{}, err
	}
	return e.scout(ctx, t, scoutPlan{})
}

func (e *Engine) scout(ctx context.Context, t db.Topic, plan scoutPlan) (ScoutResult, error) {
	var res ScoutResult
	existing, err := e.Store.ListTopicShots(ctx, t.ID)
	if err != nil {
		return res, err
	}
	// Recover partial responses even if the next network search fails.
	if t.ShotsUntagged > 0 {
		if err := e.tagPending(ctx, t, plan.pictures, &res); err != nil {
			return res, err
		}
		if res.Clean > 0 || res.Rejected > 0 && len(plan.targets) == 0 {
			return res, e.Store.SetTopicStatus(ctx, t.ID, db.TopicReady, "", e.now())
		}
	}
	known, err := e.knownVideos(ctx, t.ID, existing)
	if err != nil {
		return res, err
	}
	mods, perQuery := scoutQuery(t)
	if err := e.Store.SetTopicStatus(ctx, t.ID, db.TopicScouting, "", e.now()); err != nil {
		return res, err
	}

	dir := filepath.Join(e.Root, "adapters", "ingestion", "footage_scout")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return res, err
	}
	allHashes, err := e.Store.ListAllShotHashes(ctx)
	if err != nil {
		return res, err
	}
	hashesPayload := make([]map[string]string, 0, len(allHashes))
	for _, h := range allHashes {
		hashesPayload = append(hashesPayload, map[string]string{"dhash": h.DHash, "phash": h.PHash})
	}
	studio, err := e.Store.GetStudioBrand(ctx, t.BrandID)
	if err != nil {
		return res, err
	}
	payload := map[string]any{
		"query": t.Query, "modifiers": mods, "exclude_urls": known, "start_n": len(existing) + 1,
		"shots_dir": filepath.Join(e.Root, "data", "assets", "topics", t.ID, "shots"), "project_root": e.Root,
		"max_height": e.Config.IngestMaxHeight, "per_query": perQuery, "max_videos": 3, "min_video_sec": 20, "max_video_sec": 900,
		"head_skip_sec": 12, "tail_skip_sec": 12, "max_shots_per_video": 24,
		"shot_min_sec": float64(studio.ShotMinMs) / 1000, "shot_max_sec": float64(studio.ShotMaxMs) / 1000,
		"min_scene_sec": studio.MinSceneSec, "filter_black": studio.FilterBlack, "vision_frames": studio.VisionFrames,
		"max_hash_distance": studio.HashDistance, "existing_hashes": hashesPayload,
	}
	maps.Copy(payload, plan.sources(t, studio))
	if potURL, potErr := e.Config.PotProviderURL(); potErr == nil && potURL != "" {
		payload["pot_provider_url"] = potURL
	}
	stocks := []string{"PEXELS_API_KEY", "PIXABAY_API_KEY"}
	for _, stock := range stocks {
		if key, ok := e.Config.LookupSecret(stock); ok && strings.TrimSpace(key) != "" && studio.StockSearch {
			payload[strings.ToLower(stock)] = strings.TrimSpace(key)
		}
	}
	if agent := research.SearchAgent(e.Config.Value("RESEARCH_CONTACT")); agent != "" && len(plan.targets) > 0 && studio.StockSearch {
		payload["wiki_agent"] = agent
	}
	search, release := ctx, func() {}
	if studio.StockSearch {
		search, release = e.Config.WhileConnected(ctx, stocks...)
	}
	defer release()
	out, execErr := e.Runner.Execute(search, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: t.ID, Stage: models.StageIngestion, SchemaVersion: "1.1", Workdir: filepath.Join(e.Root, "temp", t.ID, "scout"),
		Payload: payload,
	}})
	if execErr != nil {
		reason := strings.TrimSpace(out.ErrorReason)
		if errors.Is(context.Cause(search), config.ErrDisconnected) {
			reason = "Стоки від’єднано під час пошуку. Запустіть пошук ще раз"
		}
		if reason == "" {
			reason = execErr.Error()
		}
		reason = sourceWords(reason)
		if out.CoreErr == models.CoreErrInvalidMedia {
			var tried scoutData
			if out.Result != nil {
				raw, _ := json.Marshal(out.Result.Data)
				_ = json.Unmarshal(raw, &tried)
			}
			return e.finishEmptySearch(ctx, t.ID, reason, videoURLs(tried.Videos), len(existing)+len(plan.targets) > 0)
		}
		_ = e.Store.SetTopicStatus(ctx, t.ID, db.TopicFailed, reason, e.now())
		return res, fmt.Errorf("footage scout: %s", reason)
	}
	var data scoutData
	raw, _ := json.Marshal(out.Result.Data)
	if err := json.Unmarshal(raw, &data); err != nil {
		return res, fmt.Errorf("некоректна відповідь footage scout: %w", err)
	}

	byNumber := map[int]*db.VisionSheet{}
	for i := range data.Sheets {
		sh := &data.Sheets[i]
		if len(sh.Paths) != 3 || sh.Count < 1 || sh.Count > 16 || sh.FirstN < 1 {
			return res, fmt.Errorf("Vision потребує три сітки з однаковою нумерацією")
		}
		for n := range sh.Count {
			if byNumber[sh.FirstN+n] != nil {
				return res, fmt.Errorf("повтор номера Vision")
			}
			byNumber[sh.FirstN+n] = sh
		}
	}
	res.Warnings = append(res.Warnings, sourceWarnings(data.Sources)...)
	if data.TextWarning != "" {
		res.Warnings = append(res.Warnings, data.TextWarning)
	}
	rows := make([]db.TopicShot, len(data.Shots))
	for i, s := range data.Shots {
		if byNumber[s.N] == nil {
			return res, fmt.Errorf("немає контрольних кадрів для шоту %d", s.N)
		}
		rows[i] = db.TopicShot{TextHint: s.TextHint, Vision: byNumber[s.N], Number: s.N, SourceURL: s.SourceURL, SourceTitle: s.SourceTitle, Author: s.Author, License: s.License, TakenAt: s.TakenAt, FilePath: s.FilePath,
			ThumbPath: s.ThumbPath, DurationMs: s.DurationMs, DHash: s.DHash, PHash: s.PHash, SHA256: db.FileSHA256(s.FilePath)}
	}
	inserted, err := e.Store.InsertTopicShotsWithin(ctx, t.ID, rows, e.now(), studio.HashDistance)
	if err != nil {
		return res, err
	}
	kept := make(map[string]struct{}, len(inserted))
	for _, sh := range inserted {
		kept[sh.FilePath] = struct{}{}
	}
	var discarded []db.TopicShot
	for _, sh := range rows {
		if _, ok := kept[sh.FilePath]; !ok {
			discarded = append(discarded, sh)
		}
	}
	if err := PruneShotFiles(ctx, e.Store, e.Root, discarded); err != nil {
		res.Warnings = append(res.Warnings, "Деякі дублікати залишилися на диску")
	}
	if err := e.Store.RememberFootage(ctx, t.ID, videoURLs(data.Videos), e.now()); err != nil {
		return res, err
	}
	res.Videos, res.ShotsAdded = len(data.Videos), len(inserted)
	res.Untagged = 0
	if len(inserted) > 0 {
		if err := e.tagPending(ctx, t, plan.pictures, &res); err != nil {
			return res, err
		}
	}
	return res, e.Store.SetTopicStatus(ctx, t.ID, db.TopicReady, "", e.now())
}
