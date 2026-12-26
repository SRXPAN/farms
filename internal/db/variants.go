package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"farms/internal/models"
)

// Variant mirrors one row in variants.
type Variant struct {
	RenderManifest string   `json:"render_manifest"`
	ID             string   `json:"id"`
	ClipID         string   `json:"clip_id"`
	BrandID        string   `json:"brand_id"`
	RecipeID       string   `json:"recipe_id"`
	Language       string   `json:"language"`
	HookType       string   `json:"hook_type"`
	VoiceID        string   `json:"voice_id"`
	TemplateID     string   `json:"template_id"`
	ScriptJSON     string   `json:"script_json"`
	TTSDurationSec *float64 `json:"tts_duration_sec,omitempty"`
	VideoPath      *string  `json:"video_path,omitempty"`
	CoverPath      *string  `json:"cover_path,omitempty"`
	DurationSec    *float64 `json:"duration_sec,omitempty"`
	Status         string   `json:"status"`
	RetryCount     int      `json:"retry_count"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

// CreateOrGetVariant idempotently creates a PENDING variant keyed by (clip_id, brand_id).
func (s *Store) CreateOrGetVariant(ctx context.Context, v Variant, now time.Time) (Variant, bool, error) {
	if strings.TrimSpace(v.ID) == "" {
		v.ID = "var_" + shortHashHex(v.ClipID+":"+v.BrandID, 10)
	}
	if !models.IsValidSafeID(v.ID) {
		return Variant{}, false, fmt.Errorf("небезпечний variant_id %q", v.ID)
	}
	if strings.TrimSpace(v.TemplateID) == "" {
		v.TemplateID = "default"
	}
	if strings.TrimSpace(v.ScriptJSON) == "" {
		v.ScriptJSON = "{}"
	}
	ts := FormatTime(now)
	var out Variant
	var existed bool

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const selQ = `
SELECT id, clip_id, brand_id, recipe_id, language, hook_type, voice_id, template_id,
       script_json, tts_duration_sec, video_path, cover_path, duration_sec, status,
       retry_count, created_at, updated_at,render_manifest
FROM variants WHERE clip_id = ? AND brand_id = ?`
		existing, sErr := scanVariant(conn.QueryRowContext(ctx, selQ, v.ClipID, v.BrandID))
		if sErr == nil {
			out, existed = existing, true
			return nil
		}
		if !errors.Is(sErr, sql.ErrNoRows) {
			return sErr
		}

		const insQ = `
INSERT INTO variants(
    id, clip_id, brand_id, recipe_id, language, hook_type, voice_id, template_id,
    script_json, status, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)`
		if _, iErr := conn.ExecContext(ctx, insQ, v.ID, v.ClipID, v.BrandID, v.RecipeID, v.Language, v.HookType, v.VoiceID, v.TemplateID, v.ScriptJSON, ts, ts); iErr != nil {
			return iErr
		}
		v.Status, v.CreatedAt, v.UpdatedAt = string(models.VariantPending), ts, ts
		out = v
		return nil
	})
	return out, existed, err
}

// ListVariantsBySource returns all variants linked to clips of sourceID.
func (s *Store) ListVariantsBySource(ctx context.Context, sourceID string) ([]Variant, error) {
	const q = `
SELECT v.id, v.clip_id, v.brand_id, v.recipe_id, v.language, v.hook_type, v.voice_id,
       v.template_id, v.script_json, v.tts_duration_sec, v.video_path, v.cover_path,
       v.duration_sec, v.status, v.retry_count, v.created_at, v.updated_at,v.render_manifest
FROM variants v
JOIN source_clips c ON c.id = v.clip_id
WHERE c.source_id = ?
ORDER BY v.created_at ASC, v.id ASC`
	return queryVariants(ctx, s.reader, q, sourceID)
}

// ListVariantsByStatus returns due variants in status at now, most urgent destination first
// (P1..P4, see VariantPrioritySQL), then FIFO.
func (s *Store) ListVariantsByStatus(ctx context.Context, status string, now time.Time) ([]Variant, error) {
	const q = `
SELECT v.id, v.clip_id, v.brand_id, v.recipe_id, v.language, v.hook_type, v.voice_id, v.template_id,
       v.script_json, v.tts_duration_sec, v.video_path, v.cover_path, v.duration_sec, v.status,
       v.retry_count, v.created_at, v.updated_at, v.render_manifest
FROM variants v WHERE v.status = ? AND v.storyboard_hold=0 AND (v.next_retry_at IS NULL OR v.next_retry_at <= ?)
ORDER BY ` + VariantPrioritySQL + `, v.created_at ASC, v.id ASC`
	return queryVariants(ctx, s.reader, q, status, FormatTime(now))
}

// SaveVariantMutation persists the LLM script with its CTA decision and transitions MUTATING -> MUTATED.
func (s *Store) SaveVariantMutation(ctx context.Context, id, hookType, scriptJSON string, cta VideoCTA, now time.Time) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var brandID string
		err := conn.QueryRowContext(ctx, `
UPDATE variants
SET hook_type = ?, script_json = ?, status = 'MUTATED',
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'MUTATING' RETURNING brand_id`, hookType, scriptJSON, FormatTime(now), id).Scan(&brandID)
		if errors.Is(err, sql.ErrNoRows) {
			return errVariantState
		} else if err != nil {
			return err
		}
		return saveCTA(ctx, conn, id, brandID, cta)
	})
}

// SaveVariantRender persists rendered video/cover paths and transitions RENDERING -> RENDERED.
// A new file always needs a new quality check.
func (s *Store) SaveVariantRender(ctx context.Context, id, videoPath, coverPath string, durationSec float64, now time.Time) error {
	return s.SaveRenderManifest(ctx, id, videoPath, coverPath, durationSec, "{}", now)
}

func (s *Store) SaveRenderManifest(ctx context.Context, id, videoPath, coverPath string, durationSec float64, manifest string, now time.Time, shots ...string) error {
	var cov any
	if strings.TrimSpace(coverPath) != "" {
		cov = coverPath
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var brand string
		err := conn.QueryRowContext(ctx, `
UPDATE variants
SET render_manifest=CASE WHEN json_type(render_manifest,'$.qc_repairs')='array'
    THEN json_set(?, '$.qc_repairs',json_extract(render_manifest,'$.qc_repairs')) ELSE ? END,
    tts_duration_sec=json_extract(?,'$.tts_seconds'),video_path = ?, cover_path = ?, duration_sec = ?, status = 'RENDERED', qc_status = 'PENDING', qc_report = '{}',
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'RENDERING' RETURNING brand_id`, manifest, manifest, manifest, videoPath, cov, durationSec, FormatTime(now), id).Scan(&brand)
		if errors.Is(err, sql.ErrNoRows) {
			return errVariantState
		}
		if err != nil {
			return err
		}
		return touchTopicShots(ctx, conn, brand, id, shots, now)
	})
}

// ApproveVariant transitions a variant from REVIEW_BUFFER -> READY.
func (s *Store) ApproveVariant(ctx context.Context, id string, now time.Time) error {
	return s.ApproveVariantWithForce(ctx, id, now, false)
}

func (s *Store) ApproveVariantWithForce(ctx context.Context, id string, now time.Time, force bool) error {
	err := s.updateVariantStep(ctx, `
UPDATE variants SET status = 'READY', updated_at = ?
WHERE id = ? AND status = 'REVIEW_BUFFER' AND storyboard_hold=0 AND COALESCE(video_path,'')!=''
 AND (qc_status='PASSED' OR (qc_status='FAILED' AND ?)) RETURNING id`, FormatTime(now), id, force)
	if !force && errors.Is(err, errVariantState) {
		return errors.New("потрібен готовий ролик із завершеним QC. Для відхиленого ролика потрібне явне підтвердження")
	}
	return err
}

var errVariantState = errors.New("варіант у потрібному статусі не знайдено")

func (s *Store) updateVariantStep(ctx context.Context, query string, args ...any) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var retID string
		if err := conn.QueryRowContext(ctx, query, args...).Scan(&retID); errors.Is(err, sql.ErrNoRows) {
			return errVariantState
		} else {
			return err
		}
	})
}

func queryVariants(ctx context.Context, reader *sql.DB, q string, args ...any) ([]Variant, error) {
	rows, err := reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Variant
	for rows.Next() {
		v, sErr := scanVariant(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func scanVariant(r rowScanner) (Variant, error) {
	var v Variant
	err := r.Scan(&v.ID, &v.ClipID, &v.BrandID, &v.RecipeID, &v.Language, &v.HookType, &v.VoiceID,
		&v.TemplateID, &v.ScriptJSON, &v.TTSDurationSec, &v.VideoPath, &v.CoverPath,
		&v.DurationSec, &v.Status, &v.RetryCount, &v.CreatedAt, &v.UpdatedAt, &v.RenderManifest)
	return v, err
}
