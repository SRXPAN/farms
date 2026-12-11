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

// UpdateSourceMeta stores donor metadata (title, size, duration, classified type, passport) without
// touching the state machine, so rejected donors still show what they were in the Workbench.
func (s *Store) UpdateSourceMeta(ctx context.Context, id, title string, durationSec float64, width, height int,
	sourceType, triageJSON string, now time.Time) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		_, err := conn.ExecContext(ctx, `
UPDATE sources
SET title = ?, duration_sec = NULLIF(?, 0), width = NULLIF(?, 0), height = NULLIF(?, 0),
    source_type = NULLIF(?, ''), triage_json = ?, updated_at = ?
WHERE id = ?`, title, durationSec, width, height, sourceType, triageJSON, FormatTime(now), id)
		return err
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

var retryNowTables = map[string]EntityTable{
	"source": TableSources, "clip": TableSourceClips, "variant": TableVariants, "publication": TablePublications,
}

// A due variant still needs a targeted pass when no daemon is polling.
const waitingBackoff = `worker_boot_id IS NULL AND next_retry_at IS NOT NULL
 AND status NOT IN ('FAILED','QUARANTINE','NEEDS_HUMAN')
 AND (next_retry_at > ? OR (? = 'variant' AND status IN ('PENDING','MUTATED','RENDERED')))`

// BackoffStatus rejects stale UI actions before scheduling a background job.
func (s *Store) BackoffStatus(ctx context.Context, entity, id string, now time.Time) (string, error) {
	table, ok := retryNowTables[entity]
	if !ok {
		return "", fmt.Errorf("невідома сутність %q", entity)
	}
	var status string
	q := fmt.Sprintf("SELECT status FROM %s WHERE id = ? AND "+waitingBackoff, table)
	err := s.reader.QueryRowContext(ctx, q, id, FormatTime(now), entity).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%s/%s не чекає backoff", entity, id)
	}
	return status, err
}

// RetryNow consumes a waiting retry once, including due variants in a calm checkpoint.
func (s *Store) RetryNow(ctx context.Context, entity, id string, now time.Time) (string, error) {
	table, ok := retryNowTables[entity]
	if !ok {
		return "", fmt.Errorf("невідома сутність %q (очікується source|clip|variant|publication)", entity)
	}
	var status string
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		q := fmt.Sprintf(`UPDATE %s SET next_retry_at = NULL, updated_at = ?
WHERE id = ? AND `+waitingBackoff+` RETURNING status`, string(table))
		if err := conn.QueryRowContext(ctx, q, FormatTime(now), id, FormatTime(now), entity).Scan(&status); errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%s/%s не чекає backoff — для FAILED/QUARANTINE використовуйте Retry", entity, id)
		} else if err != nil {
			return err
		}
		return nil
	})
	return status, err
}

// GetSource returns one donor by id.
func (s *Store) GetSource(ctx context.Context, id string) (Source, error) {
	row := s.reader.QueryRowContext(ctx, `
SELECT id, url, origin_platform, external_id, title, duration_sec, width, height,
       source_type, triage_json, viral_score, audio_path, media_path, status,
       retry_count, error_code, error_reason, created_at, updated_at, next_retry_at
FROM sources WHERE id = ?`, id)
	src, err := scanSource(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Source{}, fmt.Errorf("source/%s не знайдено", id)
	}
	return src, err
}
