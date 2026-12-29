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

// SourceClip mirrors one row in source_clips.
type SourceClip struct {
	ID             string   `json:"id"`
	SourceID       string   `json:"source_id"`
	StartMs        int64    `json:"start_ms"`
	EndMs          int64    `json:"end_ms"`
	RecipeID       string   `json:"recipe_id"`
	ClipPath       *string  `json:"clip_path,omitempty"`
	TranscriptPath *string  `json:"transcript_path,omitempty"`
	HookScore      *float64 `json:"hook_score,omitempty"`
	Status         string   `json:"status"`
	RetryCount     int      `json:"retry_count"`
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
}

// ListReadySourcesByStatus returns sources in status whose retry lease is due at now.
func (s *Store) ListReadySourcesByStatus(ctx context.Context, status string, now time.Time) ([]Source, error) {
	nowStr := FormatTime(now)
	const q = `
SELECT id, url, origin_platform, external_id, title, duration_sec, width, height,
       source_type, triage_json, viral_score, audio_path, media_path, status,
       retry_count, error_code, error_reason, created_at, updated_at, next_retry_at
FROM sources
WHERE status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)
ORDER BY created_at ASC, id ASC`
	rows, err := s.reader.QueryContext(ctx, q, status, nowStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Source
	for rows.Next() {
		src, sErr := scanSource(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

// GetBrandByID fetches a brand by ID.
func (s *Store) GetBrandByID(ctx context.Context, id string) (Brand, error) {
	const q = `
SELECT id, slug, name, niche, language, market_country, target_timezone,
       persona_prompt, voice_id, template_id, offer_url, utm_campaign, cta_text,
       auto_approve, status, created_at, updated_at
FROM brands WHERE id = ?`
	var b Brand
	var autoApp int
	err := s.reader.QueryRowContext(ctx, q, id).Scan(
		&b.ID, &b.Slug, &b.Name, &b.Niche, &b.Language, &b.MarketCountry, &b.TargetTimezone,
		&b.PersonaPrompt, &b.VoiceID, &b.TemplateID, &b.OfferURL, &b.UTMCampaign, &b.CTAText,
		&autoApp, &b.Status, &b.CreatedAt, &b.UpdatedAt,
	)
	b.AutoApprove = autoApp == 1
	return b, err
}

// CreateOrGetClip idempotently creates a PENDING source_clip keyed by (source_id, start_ms, end_ms).
func (s *Store) CreateOrGetClip(ctx context.Context, c SourceClip, now time.Time) (SourceClip, bool, error) {
	if strings.TrimSpace(c.ID) == "" {
		c.ID = "clip_" + shortHashHex(fmt.Sprintf("%s:%d:%d", c.SourceID, c.StartMs, c.EndMs), 10)
	}
	if !models.IsValidSafeID(c.ID) {
		return SourceClip{}, false, fmt.Errorf("небезпечний clip_id %q", c.ID)
	}
	ts := FormatTime(now)
	var out SourceClip
	var existed bool

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		const selQ = `
SELECT id, source_id, start_ms, end_ms, recipe_id, clip_path, transcript_path,
       hook_score, status, retry_count, created_at, updated_at
FROM source_clips WHERE source_id = ? AND start_ms = ? AND end_ms = ?`
		existing, sErr := scanClip(conn.QueryRowContext(ctx, selQ, c.SourceID, c.StartMs, c.EndMs))
		if sErr == nil {
			out, existed = existing, true
			return nil
		}
		if !errors.Is(sErr, sql.ErrNoRows) {
			return sErr
		}

		const insQ = `
INSERT INTO source_clips(
    id, source_id, start_ms, end_ms, recipe_id, transcript_path, hook_score, status, created_at, updated_at
) VALUES(?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)`
		if _, iErr := conn.ExecContext(ctx, insQ, c.ID, c.SourceID, c.StartMs, c.EndMs, c.RecipeID, c.TranscriptPath, c.HookScore, ts, ts); iErr != nil {
			return iErr
		}
		c.Status, c.CreatedAt, c.UpdatedAt = string(models.ClipPending), ts, ts
		out = c
		return nil
	})
	return out, existed, err
}

// GetClip returns a source_clip by ID.
func (s *Store) GetClip(ctx context.Context, id string) (SourceClip, error) {
	const q = `
SELECT id, source_id, start_ms, end_ms, recipe_id, clip_path, transcript_path,
       hook_score, status, retry_count, created_at, updated_at
FROM source_clips WHERE id = ?`
	return scanClip(s.reader.QueryRowContext(ctx, q, id))
}

// ListClipsBySource returns all clips belonging to sourceID ordered by start_ms.
func (s *Store) ListClipsBySource(ctx context.Context, sourceID string) ([]SourceClip, error) {
	const q = `
SELECT id, source_id, start_ms, end_ms, recipe_id, clip_path, transcript_path,
       hook_score, status, retry_count, created_at, updated_at
FROM source_clips WHERE source_id = ? ORDER BY start_ms ASC, id ASC`
	return queryClips(ctx, s.reader, q, sourceID)
}

// ListClipsByStatus returns due clips in status at now.
func (s *Store) ListClipsByStatus(ctx context.Context, status string, now time.Time) ([]SourceClip, error) {
	const q = `
SELECT id, source_id, start_ms, end_ms, recipe_id, clip_path, transcript_path,
       hook_score, status, retry_count, created_at, updated_at
FROM source_clips WHERE status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)
ORDER BY created_at ASC, id ASC`
	return queryClips(ctx, s.reader, q, status, FormatTime(now))
}

// UpdateClipReady saves cut artifact paths and moves source_clip CUTTING -> READY.
func (s *Store) UpdateClipReady(ctx context.Context, id, clipPath, transcriptPath string, now time.Time) error {
	ts := FormatTime(now)
	var tp any
	if strings.TrimSpace(transcriptPath) != "" {
		tp = transcriptPath
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := stillMine(ctx, conn, TableSourceClips, id); err != nil {
			return err
		}
		const q = `
UPDATE source_clips
SET clip_path = ?, transcript_path = COALESCE(?, transcript_path), status = 'READY',
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = 'CUTTING'
RETURNING id`
		var retID string
		if err := conn.QueryRowContext(ctx, q, clipPath, tp, ts, id).Scan(&retID); errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("кліп %q у статусі CUTTING не знайдено", id)
		} else {
			return err
		}
	})
}

func queryClips(ctx context.Context, reader *sql.DB, q string, args ...any) ([]SourceClip, error) {
	rows, err := reader.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceClip
	for rows.Next() {
		c, sErr := scanClip(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func scanClip(r rowScanner) (SourceClip, error) {
	var c SourceClip
	err := r.Scan(&c.ID, &c.SourceID, &c.StartMs, &c.EndMs, &c.RecipeID, &c.ClipPath, &c.TranscriptPath,
		&c.HookScore, &c.Status, &c.RetryCount, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}
