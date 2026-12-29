package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// ProblemItem represents a job currently stuck in FAILED, QUARANTINE, or NEEDS_HUMAN.
type ProblemItem struct {
	Entity      string `json:"entity"`
	ID          string `json:"id"`
	Status      string `json:"status"`
	ErrorCode   string `json:"error_code"`
	ErrorReason string `json:"error_reason"`
	UpdatedAt   string `json:"updated_at"`
}

// StatusReport summarizes daemon liveness, entity status counts, and problem items.
type StatusReport struct {
	DaemonRunning bool                      `json:"daemon_running"`
	Counts        map[string]map[string]int `json:"counts"`
	Problems      []ProblemItem             `json:"problems"`
}

// GetStatusReport inspects factory.lock and queries SQLite status counts and problem rows.
func (s *Store) GetStatusReport(ctx context.Context, lockPath string) (StatusReport, error) {
	report := StatusReport{
		Counts: make(map[string]map[string]int),
	}

	if strings.TrimSpace(lockPath) != "" {
		lock, err := AcquireDaemonLock(lockPath)
		if errors.Is(err, ErrDaemonAlreadyRunning) {
			report.DaemonRunning = true
		} else if err == nil {
			_ = lock.Release()
		}
	}

	countQueries := []struct {
		key string
		sql string
	}{
		{"brands", "SELECT status, COUNT(*) FROM brands GROUP BY status"},
		{"platform_accounts", "SELECT account_status, COUNT(*) FROM platform_accounts GROUP BY account_status"},
		{"sources", "SELECT status, COUNT(*) FROM sources GROUP BY status"},
		{"source_clips", "SELECT status, COUNT(*) FROM source_clips GROUP BY status"},
		{"variants", "SELECT status, COUNT(*) FROM variants GROUP BY status"},
		{"publications", "SELECT CASE WHEN status='PUBLISHED' AND studio_visibility IS NOT 'public' THEN upper(coalesce(studio_visibility,'unknown')) ELSE status END, COUNT(*) FROM publications GROUP BY 1"},
	}

	for _, cq := range countQueries {
		m := make(map[string]int)
		rows, err := s.reader.QueryContext(ctx, cq.sql)
		if err != nil {
			return report, fmt.Errorf("підрахунок статусів %s: %w", cq.key, err)
		}
		for rows.Next() {
			var st string
			var cnt int
			if err := rows.Scan(&st, &cnt); err != nil {
				_ = rows.Close()
				return report, err
			}
			m[st] = cnt
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return report, err
		}
		_ = rows.Close()
		report.Counts[cq.key] = m
	}

	const probQ = `
SELECT entity, id, status, COALESCE(error_code, ''), COALESCE(error_reason, ''), updated_at FROM (
    SELECT 'source' AS entity, id, status, error_code, error_reason, updated_at FROM sources
    UNION ALL
    SELECT 'clip' AS entity, id, status, error_code, error_reason, updated_at FROM source_clips
    UNION ALL
    SELECT 'variant' AS entity, id, status, error_code, error_reason, updated_at FROM variants
    UNION ALL
    SELECT 'publication' AS entity, id, status, error_code, error_reason, updated_at FROM publications
)
WHERE status IN ('NEEDS_HUMAN', 'ACTION_REQUIRED', 'QUARANTINE', 'FAILED')
ORDER BY updated_at DESC
LIMIT 15`

	pRows, err := s.reader.QueryContext(ctx, probQ)
	if err != nil {
		return report, fmt.Errorf("читання проблемних задач: %w", err)
	}
	defer pRows.Close()

	for pRows.Next() {
		var it ProblemItem
		if err := pRows.Scan(&it.Entity, &it.ID, &it.Status, &it.ErrorCode, &it.ErrorReason, &it.UpdatedAt); err != nil {
			return report, err
		}
		report.Problems = append(report.Problems, it)
	}
	return report, pRows.Err()
}

// ErrBannedMaybeOnline refuses to rewrite a post that may be online in a banned channel into a post of another one.
var ErrBannedMaybeOnline = errors.New("канал заблоковано, а цей пост міг у ньому вийти. Його запис лишається. Для іншого каналу заплануйте це відео окремо")

// ManualRetry resets a FAILED, QUARANTINE, or NEEDS_HUMAN job back to the latest
// valid calm checkpoint while preserving expensive artifacts already on disk.
func (s *Store) ManualRetry(ctx context.Context, entity, id string, forceReupload bool, now time.Time) (string, error) {
	entity = strings.ToLower(strings.TrimSpace(entity))
	id = strings.TrimSpace(id)
	ts := FormatTime(now)
	var targetStatus string

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		switch entity {
		case "source":
			var cur, srcType, audioPath, mediaPath string
			err := conn.QueryRowContext(
				ctx,
				"SELECT status, COALESCE(source_type, ''), COALESCE(audio_path, ''), COALESCE(media_path, '') FROM sources WHERE id = ?",
				id,
			).Scan(&cur, &srcType, &audioPath, &mediaPath)
			if err != nil {
				return wrapNotFound(entity, id, err)
			}
			if !isRetryEligible(cur) {
				return fmt.Errorf("source/%s у статусі %s не підлягає ручному retry", id, cur)
			}
			targetStatus = "PENDING"
			if srcType != "" && (validArtifactExists(audioPath) || validArtifactExists(mediaPath)) {
				targetStatus = "TRIAGED"
			}
			_, err = conn.ExecContext(ctx, resetSQL("sources"), targetStatus, ts, id)
			return err

		case "clip":
			var cur string
			err := conn.QueryRowContext(ctx, "SELECT status FROM source_clips WHERE id = ?", id).Scan(&cur)
			if err != nil {
				return wrapNotFound(entity, id, err)
			}
			if !isRetryEligible(cur) {
				return fmt.Errorf("clip/%s у статусі %s не підлягає ручному retry", id, cur)
			}
			targetStatus = "PENDING"
			_, err = conn.ExecContext(ctx, resetSQL("source_clips"), targetStatus, ts, id)
			return err

		case "variant":
			var cur, scriptJSON, videoPath string
			err := conn.QueryRowContext(
				ctx,
				"SELECT status, COALESCE(script_json, ''), COALESCE(video_path, '') FROM variants WHERE id = ?",
				id,
			).Scan(&cur, &scriptJSON, &videoPath)
			if err != nil {
				return wrapNotFound(entity, id, err)
			}
			if !isRetryEligible(cur) {
				return fmt.Errorf("variant/%s у статусі %s не підлягає ручному retry", id, cur)
			}
			targetStatus = "PENDING"
			switch {
			case validArtifactExists(videoPath):
				targetStatus = "RENDERED"
			case strings.TrimSpace(scriptJSON) != "" && strings.TrimSpace(scriptJSON) != "{}":
				targetStatus = "MUTATED"
			}
			_, err = conn.ExecContext(ctx, resetSQL("variants"), targetStatus, ts, id)
			return err

		case "publication":
			var cur, accID, platform, brandID, accStatus, variantID string
			var commitPoint int
			const q = `
SELECT p.status, p.commit_point_reached, p.account_id, p.platform, pa.brand_id, pa.account_status, p.variant_id
FROM publications p
JOIN platform_accounts pa ON pa.id = p.account_id
WHERE p.id = ?`
			err := conn.QueryRowContext(ctx, q, id).Scan(&cur, &commitPoint, &accID, &platform, &brandID, &accStatus, &variantID)
			if err != nil {
				return wrapNotFound(entity, id, err)
			}
			if !isRetryEligible(cur) {
				return fmt.Errorf("publication/%s у статусі %s не підлягає ручному retry", id, cur)
			}
			if commitPoint == 1 && !forceReupload {
				return fmt.Errorf("publication/%s вже дійшла до точки відправки (commit_point_reached=1): перевірте платформу вручну або передайте --force-reupload", id)
			}
			if accStatus == "BANNED" && commitPoint == 1 {
				return ErrBannedMaybeOnline // the row is the only memory of that channel
			}
			if accStatus == "BANNED" {
				var repID string
				rErr := conn.QueryRowContext(
					ctx,
					`SELECT id FROM platform_accounts a WHERE brand_id = ? AND platform = ? AND account_status = 'ACTIVE'
 AND NOT EXISTS (SELECT 1 FROM publications WHERE variant_id = ? AND account_id = a.id AND status <> 'SUPERSEDED') LIMIT 1`,
					brandID, platform, variantID,
				).Scan(&repID)
				if errors.Is(rErr, sql.ErrNoRows) {
					return errors.New("канал заблоковано, а вільного каналу цього бренду для відео немає. Відновіть канал або додайте інший")
				}
				if rErr != nil {
					return rErr
				}
				accID = repID
			}
			targetStatus = "SCHEDULED"
			_, err = conn.ExecContext(
				ctx,
				`UPDATE publications
SET status = ?, account_id = ?, commit_point_reached = 0, retry_count = 0,
    next_retry_at = NULL, worker_boot_id = NULL, locked_at = NULL,
    error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ?`,
				targetStatus, accID, ts, id,
			)
			if err == nil { // the refused container of Meta never becomes ready, the next try makes a new one
				_, err = conn.ExecContext(ctx, "DELETE FROM meta_containers WHERE publication_id=?", id)
			}
			return err

		default:
			return fmt.Errorf("невідома сутність %q (очікується source|clip|variant|publication)", entity)
		}
	})
	return targetStatus, err
}

func resetSQL(table string) string {
	return fmt.Sprintf(`
UPDATE %s
SET status = ?, retry_count = 0, next_retry_at = NULL, worker_boot_id = NULL, locked_at = NULL,
    error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ?`, table)
}

// ResolvePublication reconciles one uncertain delivery. Reauthorizing an account is a separate action.
func (s *Store) ResolvePublication(ctx context.Context, id, action, link, visibility string, now time.Time) error {
	// NEEDS_HUMAN is the same question after a crash past the commit point: is the post online?
	var status string
	if err := s.reader.QueryRowContext(ctx, "SELECT status FROM publications WHERE id=?", id).Scan(&status); err != nil || (status != "ACTION_REQUIRED" && status != "NEEDS_HUMAN") {
		return errors.New("слот уже не чекає на перевірку, оновіть список")
	}
	if action == "confirm" {
		return s.confirmPost(ctx, id, link, visibility, status, now)
	}
	if link != "" || visibility != "" || (action != "retry" && action != "cancel") {
		return errors.New("некоректна дія зі слотом")
	}
	target := "CANCELLED"
	if action == "retry" {
		target = "SCHEDULED"
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		err := c.QueryRowContext(ctx, `UPDATE publications SET status=?,commit_point_reached=CASE WHEN ?='SCHEDULED' THEN 0 ELSE commit_point_reached END,
 retry_count=0, next_retry_at=NULL,worker_boot_id=NULL,locked_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status=? RETURNING id`, target, target, FormatTime(now), id, status).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return errors.New("слот уже не чекає на перевірку, оновіть список")
		}
		if err == nil && target == "SCHEDULED" { // the refused container of Meta never becomes ready, the next try makes a new one
			_, err = c.ExecContext(ctx, "DELETE FROM meta_containers WHERE publication_id=?", id)
		}
		return err
	})
}

func isRetryEligible(status string) bool {
	return status == "FAILED" || status == "QUARANTINE" || status == "NEEDS_HUMAN"
}

func wrapNotFound(entity, id string, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s/%s не знайдено", entity, id)
	}
	return err
}

func validArtifactExists(path string) bool {
	p := strings.TrimSpace(path)
	if p == "" || strings.HasSuffix(p, ".part") {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 0
}
