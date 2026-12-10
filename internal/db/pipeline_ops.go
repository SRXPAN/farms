package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// HasActivePublication reports whether variantID already has a non-SUPERSEDED publication on platform,
// so the scheduler never recomputes Drip-Feed slots for variants that are already queued.
func (s *Store) HasActivePublication(ctx context.Context, variantID, platform string) (bool, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, `
SELECT COUNT(*) FROM publications
WHERE variant_id = ? AND platform = ? AND status != 'SUPERSEDED'`, variantID, platform).Scan(&n)
	return n > 0, err
}

// UpdateSourcePassport persists the enriched triage passport (language, speech density) in
// sources.triage_json without touching the state machine fields.
func (s *Store) UpdateSourcePassport(ctx context.Context, id, triageJSON string, now time.Time) error {
	if strings.TrimSpace(triageJSON) == "" {
		return errors.New("порожній triage_json")
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx,
			"UPDATE sources SET triage_json = ?, updated_at = ? WHERE id = ?",
			triageJSON, FormatTime(now), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return fmt.Errorf("source/%s не знайдено", id)
		}
		return nil
	})
}

// RecordVariantDuration stores the duration measured by ffprobe on the rendered file, so meta.json
// reports the real video length instead of the clip bounds.
func (s *Store) RecordVariantDuration(ctx context.Context, id string, durationSec float64, now time.Time) error {
	if durationSec <= 0 {
		return nil
	}
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx,
			"UPDATE variants SET duration_sec = ?, updated_at = ? WHERE id = ?",
			durationSec, FormatTime(now), id)
		return err
	})
}

// GetSource returns one donor by id.
func (s *Store) GetSource(ctx context.Context, id string) (Source, error) {
	row := s.reader.QueryRowContext(ctx, `
SELECT id, url, origin_platform, external_id, title, duration_sec, width, height,
       source_type, triage_json, viral_score, audio_path, media_path, status,
       retry_count, error_code, error_reason, created_at, updated_at
FROM sources WHERE id = ?`, id)
	src, err := scanSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, fmt.Errorf("source/%s не знайдено", id)
	}
	return src, err
}
