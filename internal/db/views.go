package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ClipView is a source clip with its last error, for the Workbench pipeline tables.
type ClipView struct {
	SourceClip
	ErrorCode   string `json:"error_code"`
	ErrorReason string `json:"error_reason"`
	NextRetryAt string `json:"next_retry_at"`
}

// VariantView joins a variant with its brand, clip window and latest active publication.
type VariantView struct {
	Variant
	ErrorCode      string `json:"error_code"`
	ErrorReason    string `json:"error_reason"`
	BrandName      string `json:"brand_name"`
	SourceID       string `json:"source_id"`
	ClipStartMs    int64  `json:"clip_start_ms"`
	ClipEndMs      int64  `json:"clip_end_ms"`
	PubID          string `json:"publication_id"`
	PostHeld       bool   `json:"post_held"` // a post waits, is out or may be out: the film and its text do not change
	PubStatus      string `json:"publication_status"`
	PubURL         string `json:"post_url"`
	PubScheduledAt string `json:"scheduled_at"`
	NextRetryAt    string `json:"next_retry_at"`
	StoryboardHold bool   `json:"storyboard_hold"`
	DurationPreset string `json:"duration_preset"`
	QCStatus       string `json:"qc_status"`
	QCReport       string `json:"qc_report"` // JSON written by internal/qc
	CheckID        int64  `json:"check_id"`  // the last check of the file: an approval names the one that was on the screen
	CTAApplied     bool   `json:"cta_applied"`
	OfferURL       string `json:"resolved_offer_url"`
}

// EventRow is one persisted pipeline event for the live log stream.
type EventRow struct {
	ID          int64   `json:"id"`
	JobID       string  `json:"job_id"`
	EntityType  string  `json:"entity_type"`
	EntityID    string  `json:"entity_id"`
	Stage       string  `json:"stage"`
	BrandID     string  `json:"brand_id"`
	Status      string  `json:"status"`
	ProgressPct float64 `json:"progress_pct"`
	StepLabel   string  `json:"step_label"`
	CreatedAt   string  `json:"created_at"`
}

// ListClipViews returns the newest clips (all sources) with error details.
func (s *Store) ListClipViews(ctx context.Context, limit int) ([]ClipView, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT id, source_id, start_ms, end_ms, recipe_id, clip_path, transcript_path, hook_score,
       status, retry_count, created_at, updated_at, COALESCE(error_code, ''), COALESCE(error_reason, ''),
       COALESCE(next_retry_at, '')
FROM source_clips ORDER BY created_at DESC, id ASC LIMIT ?`, clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ClipView
	for rows.Next() {
		var c ClipView
		if err := rows.Scan(&c.ID, &c.SourceID, &c.StartMs, &c.EndMs, &c.RecipeID, &c.ClipPath, &c.TranscriptPath,
			&c.HookScore, &c.Status, &c.RetryCount, &c.CreatedAt, &c.UpdatedAt, &c.ErrorCode, &c.ErrorReason, &c.NextRetryAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const variantViewQ = `
SELECT v.id, v.clip_id, v.brand_id, v.recipe_id, v.language, v.hook_type, v.voice_id, v.template_id,
       v.script_json, v.tts_duration_sec, v.video_path, v.cover_path, v.duration_sec, v.status,
       v.retry_count, v.created_at, v.updated_at, COALESCE(v.error_code, ''), COALESCE(v.error_reason, ''),
       b.name, c.source_id, c.start_ms, c.end_ms,
       COALESCE(p.id, ''), COALESCE(p.status, ''), COALESCE(p.post_url, ''), COALESCE(p.scheduled_at, ''),
       COALESCE(v.next_retry_at, ''), v.storyboard_hold,
       v.duration_preset, v.qc_status, v.qc_report, v.cta_applied, v.resolved_offer_url,v.render_manifest,
       EXISTS(SELECT 1 FROM publications WHERE variant_id=v.id AND ` + takenPost + `),
       COALESCE((SELECT max(id) FROM video_decisions WHERE variant_id=v.id), 0)
FROM variants v
JOIN brands b ON b.id = v.brand_id
JOIN source_clips c ON c.id = v.clip_id
LEFT JOIN publications p ON p.id = (
    SELECT id FROM publications WHERE variant_id = v.id AND status != 'SUPERSEDED'
    ORDER BY created_at DESC LIMIT 1)`

// ListVariantViews returns the newest variants with brand, clip and publication details.
func (s *Store) ListVariantViews(ctx context.Context, limit int) ([]VariantView, error) {
	rows, err := s.reader.QueryContext(ctx, variantViewQ+" ORDER BY v.created_at DESC, v.id ASC LIMIT ?", clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VariantView
	for rows.Next() {
		v, sErr := scanVariantView(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// GetVariantView returns one variant with joined details.
func (s *Store) GetVariantView(ctx context.Context, id string) (VariantView, error) {
	v, err := scanVariantView(s.reader.QueryRowContext(ctx, variantViewQ+" WHERE v.id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return VariantView{}, fmt.Errorf("variant/%s не знайдено", id)
	}
	return v, err
}

func scanVariantView(r rowScanner) (VariantView, error) {
	var v VariantView
	err := r.Scan(&v.ID, &v.ClipID, &v.BrandID, &v.RecipeID, &v.Language, &v.HookType, &v.VoiceID, &v.TemplateID,
		&v.ScriptJSON, &v.TTSDurationSec, &v.VideoPath, &v.CoverPath, &v.DurationSec, &v.Status,
		&v.RetryCount, &v.CreatedAt, &v.UpdatedAt, &v.ErrorCode, &v.ErrorReason,
		&v.BrandName, &v.SourceID, &v.ClipStartMs, &v.ClipEndMs,
		&v.PubID, &v.PubStatus, &v.PubURL, &v.PubScheduledAt, &v.NextRetryAt, &v.StoryboardHold,
		&v.DurationPreset, &v.QCStatus, &v.QCReport, &v.CTAApplied, &v.OfferURL, &v.RenderManifest, &v.PostHeld, &v.CheckID)
	return v, err
}

// ListRecentEvents returns pipeline events with id > afterID (oldest first). With afterID <= 0
// it returns the last `limit` events, so a freshly opened UI shows recent history.
func (s *Store) ListRecentEvents(ctx context.Context, afterID int64, limit int) ([]EventRow, error) {
	limit = clampLimit(limit)
	q := `
SELECT id, job_id, entity_type, entity_id, stage, COALESCE(brand_id, ''), status, progress_pct, step_label, created_at
FROM pipeline_events WHERE id > ? ORDER BY id ASC LIMIT ?`
	args := []any{afterID, limit}
	if afterID <= 0 {
		q = `
SELECT * FROM (
  SELECT id, job_id, entity_type, entity_id, stage, COALESCE(brand_id, ''), status, progress_pct, step_label, created_at
  FROM pipeline_events ORDER BY id DESC LIMIT ?) ORDER BY id ASC`
		args = []any{limit}
	}
	rows, err := s.reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		if err := rows.Scan(&e.ID, &e.JobID, &e.EntityType, &e.EntityID, &e.Stage, &e.BrandID, &e.Status,
			&e.ProgressPct, &e.StepLabel, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func clampLimit(n int) int {
	if n <= 0 || n > 1000 {
		return 200
	}
	return n
}
