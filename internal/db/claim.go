package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/models"
)

// EntityTable restricts CAS transitions to the 4 state-machine job tables.
type EntityTable string

const (
	TableSources      EntityTable = "sources"
	TableSourceClips  EntityTable = "source_clips"
	TableVariants     EntityTable = "variants"
	TablePublications EntityTable = "publications"
)

// RecoveryReport summarizes startup crash recovery across tables and temp files.
type RecoveryReport struct {
	RecoveredJobs     int
	VerifiedHumanPubs int
	RemovedPartFiles  int
}

func validateTransition(table EntityTable, from, to string) error {
	if table == TablePublications && from == "ACTION_REQUIRED" {
		return errors.New("потрібне явне рішення щодо слота")
	}
	if table == TableVariants && from == "REVIEW_BUFFER" && to == "READY" {
		return errors.New("використайте Approve із перевіркою QC")
	}
	switch table {
	case TableSources:
		if !models.CanTransitionSource(models.SourceStatus(from), models.SourceStatus(to)) {
			return fmt.Errorf("неприпустимий перехід sources: %s -> %s", from, to)
		}
	case TableSourceClips:
		if !models.CanTransitionClip(models.ClipStatus(from), models.ClipStatus(to)) {
			return fmt.Errorf("неприпустимий перехід source_clips: %s -> %s", from, to)
		}
	case TableVariants:
		if !models.CanTransitionVariant(models.VariantStatus(from), models.VariantStatus(to)) {
			return fmt.Errorf("неприпустимий перехід variants: %s -> %s", from, to)
		}
	case TablePublications:
		if !models.CanTransitionPublication(models.PublicationStatus(from), models.PublicationStatus(to)) {
			return fmt.Errorf("неприпустимий перехід publications: %s -> %s", from, to)
		}
	default:
		return fmt.Errorf("невідома таблиця станів %q", table)
	}
	return nil
}

func calmCheckpoint(table EntityTable, active string) (string, bool) {
	switch table {
	case TableSources:
		s, ok := models.CalmSourceCheckpoint(models.SourceStatus(active))
		return string(s), ok
	case TableSourceClips:
		s, ok := models.CalmClipCheckpoint(models.ClipStatus(active))
		return string(s), ok
	case TableVariants:
		s, ok := models.CalmVariantCheckpoint(models.VariantStatus(active))
		return string(s), ok
	case TablePublications:
		s, ok := models.CalmPublicationCheckpoint(models.PublicationStatus(active))
		return string(s), ok
	default:
		return "", false
	}
}

// ClaimJob atomically transitions a resting/retry-ready job to an active -ING state
// using compare-and-set UPDATE ... RETURNING inside BEGIN IMMEDIATE.
func (s *Store) ClaimJob(ctx context.Context, table EntityTable, id, fromStatus, toStatus, bootID string, now time.Time) (bool, error) {
	if err := validateTransition(table, fromStatus, toStatus); err != nil {
		return false, err
	}
	if strings.TrimSpace(bootID) == "" {
		return false, errors.New("worker_boot_id обов'язковий для ClaimJob")
	}

	nowStr := FormatTime(now)
	guard := ""
	if table == TableVariants {
		guard = " AND storyboard_hold=0"
	}
	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, worker_boot_id = ?, locked_at = ?, updated_at = ?
WHERE id = ? AND status = ? AND (next_retry_at IS NULL OR next_retry_at <= ?)%s
RETURNING id`, string(table), guard)

	claimed := false
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var returnedID string
		qErr := conn.QueryRowContext(ctx, query, toStatus, bootID, nowStr, nowStr, id, fromStatus, nowStr).Scan(&returnedID)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		if qErr != nil {
			return qErr
		}
		claimed = true
		return nil
	})
	return claimed, err
}

// AdvanceStatus atomically transitions a job to its next resting state and clears lease/retry fields.
func (s *Store) AdvanceStatus(ctx context.Context, table EntityTable, id, fromStatus, toStatus string, now time.Time) error {
	if err := validateTransition(table, fromStatus, toStatus); err != nil {
		return err
	}
	nowStr := FormatTime(now)
	query := fmt.Sprintf(`
UPDATE %s
SET status = ?, worker_boot_id = NULL, locked_at = NULL, next_retry_at = NULL,
    error_code = NULL, error_reason = NULL, updated_at = ?
WHERE id = ? AND status = ?
RETURNING id`, string(table))

	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := stillMine(ctx, conn, table, id); err != nil {
			return err
		}
		var returnedID string
		err := conn.QueryRowContext(ctx, query, toStatus, nowStr, id, fromStatus).Scan(&returnedID)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("задачу %s/%s у статусі %s не знайдено для переходу в %s", table, id, fromStatus, toStatus)
		}
		return err
	})
}

// MarkPublicationCommitPoint sets commit_point_reached=1 right before final Publish click.
func (s *Store) MarkPublicationCommitPoint(ctx context.Context, pubID string, now time.Time) error {
	nowStr := FormatTime(now)
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var id string
		err := conn.QueryRowContext(
			ctx,
			"UPDATE publications SET commit_point_reached = 1, updated_at = ? WHERE id = ? AND status = 'PUBLISHING' AND commit_point_reached = 0 RETURNING id",
			nowStr, pubID,
		).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("публікацію %s не знайдено", pubID)
		}
		return err
	})
}

// RecordFailure transitions an active job on failure according to retryability,
// MaxRetries quarantine threshold, and publication commit_point_reached safety.
func (s *Store) RecordFailure(
	ctx context.Context,
	table EntityTable,
	id, activeStatus string,
	errCode models.CoreErrorCode,
	redactedReason string,
	now time.Time,
) (string, error) {
	nowStr := FormatTime(now)
	var nextStatus string

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if err := stillMine(ctx, conn, table, id); err != nil {
			return err
		}
		var curStatus string
		var retryCount int
		var commitPoint int

		if table == TablePublications {
			qErr := conn.QueryRowContext(
				ctx,
				"SELECT status, retry_count, commit_point_reached FROM publications WHERE id = ?",
				id,
			).Scan(&curStatus, &retryCount, &commitPoint)
			if qErr != nil {
				return qErr
			}
		} else {
			qErr := conn.QueryRowContext(
				ctx,
				fmt.Sprintf("SELECT status, retry_count FROM %s WHERE id = ?", string(table)),
				id,
			).Scan(&curStatus, &retryCount)
			if qErr != nil {
				return qErr
			}
		}

		if curStatus != activeStatus {
			return fmt.Errorf("задача %s/%s у статусі %s, очікувався %s", table, id, curStatus, activeStatus)
		}

		var nextRetryAt any
		newRetries := retryCount
		finalCode := string(errCode)
		// error_code is stored separately: never repeat it as the reason prefix ("CODE: CODE: ...").
		finalReason := strings.TrimSpace(strings.TrimPrefix(redactedReason, finalCode+":"))

		spent := false
		if table == TableVariants && activeStatus == string(models.VariantRendering) && models.IsRetryableError(errCode) {
			var err error
			if spent, err = spendRepair(ctx, conn, id, redactedReason); err != nil {
				return err
			}
		}

		switch {
		case spent:
			nextStatus = string(models.VariantFailed)
			finalReason = "вичерпано автоматичні виправлення: " + finalReason
		case table == TablePublications && commitPoint == 1:
			nextStatus = string(models.PubNeedsHuman)
			finalCode = string(models.CoreErrVerifyIfPublished)
		case table == TablePublications && errCode == models.CoreErrNeedsHuman:
			nextStatus = string(models.PubNeedsHuman)
		case models.IsRetryableError(errCode):
			newRetries++
			if newRetries >= models.MaxRetries {
				nextStatus = string(models.SourceQuarantine)
			} else {
				cp, ok := calmCheckpoint(table, activeStatus)
				if !ok {
					return fmt.Errorf("немає спокійного чекпоінта для %s/%s", table, activeStatus)
				}
				nextStatus = cp
				nextRetryAt = FormatTime(now.Add(models.BackoffDuration(newRetries)))
			}
		default:
			nextStatus = string(models.SourceFailed)
		}

		if err := validateTransition(table, activeStatus, nextStatus); err != nil {
			return err
		}

		upd := fmt.Sprintf(`
UPDATE %s
SET status = ?, retry_count = ?, next_retry_at = ?, worker_boot_id = NULL, locked_at = NULL,
    error_code = ?, error_reason = ?, updated_at = ?
WHERE id = ? AND status = ?`, string(table))
		res, uErr := conn.ExecContext(ctx, upd, nextStatus, newRetries, nextRetryAt, finalCode, finalReason, nowStr, id, activeStatus)
		if uErr != nil {
			return uErr
		}
		if rows, _ := res.RowsAffected(); rows != 1 {
			return fmt.Errorf("конфлікт оновлення %s/%s", table, id)
		}
		return nil
	})
	return nextStatus, err
}

// RecoverStuckJobs resets orphaned -ING jobs from previous daemon boots or stale locks
// back to calm checkpoints (never touching QUARANTINE or NEEDS_HUMAN), routes post-commit
// publications to NEEDS_HUMAN(VERIFY_IF_PUBLISHED), and removes orphan *.part files.
func (s *Store) RecoverStuckJobs(
	ctx context.Context,
	currentBootID string,
	now time.Time,
	staleAfter time.Duration,
	scanDirs ...string,
) (RecoveryReport, error) {
	return s.recoverStuckJobs(ctx, currentBootID, now, staleAfter, true, scanDirs...)
}

func (s *Store) recoverStuckJobs(ctx context.Context, currentBootID string, now time.Time, staleAfter time.Duration, publications bool, scanDirs ...string) (RecoveryReport, error) {
	var report RecoveryReport
	nowStr := FormatTime(now)
	staleCutoff := FormatTime(now.Add(-staleAfter))

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		if publications {
			const pubCommitQ = `
UPDATE publications AS p
SET status = 'NEEDS_HUMAN', error_code = 'VERIFY_IF_PUBLISHED',
    error_reason = 'процес перервано після точки відправки; перевірте публікацію вручну',
    worker_boot_id = NULL, locked_at = NULL, updated_at = ?
WHERE status = 'PUBLISHING' AND commit_point_reached = 1 AND NOT ` + pollingMeta + `
  AND (worker_boot_id IS NULL OR worker_boot_id != ? OR locked_at <= ?)`
			res, err := conn.ExecContext(ctx, pubCommitQ, nowStr, currentBootID, staleCutoff)
			if err != nil {
				return fmt.Errorf("recovery publications(commit_point=1): %w", err)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				report.VerifiedHumanPubs += int(n)
				report.RecoveredJobs += int(n)
			}

		}
		steps := []struct {
			table  EntityTable
			active string
			calm   string
		}{
			{TableSources, string(models.SourceDownloading), string(models.SourcePending)},
			{TableSources, string(models.SourceTranscribing), string(models.SourceTriaged)},
			{TableSourceClips, string(models.ClipCutting), string(models.ClipPending)},
			{TableVariants, string(models.VariantMutating), string(models.VariantPending)},
			{TableVariants, string(models.VariantRendering), string(models.VariantMutated)},
			{TableVariants, string(models.VariantValidating), string(models.VariantRendered)},
			{TablePublications, string(models.PubPublishing), string(models.PubScheduled)},
		}

		for _, st := range steps {
			if st.table == TablePublications && !publications {
				continue
			}
			guard := ""
			if st.table == TablePublications {
				guard = " AND commit_point_reached=0"
			}
			q := fmt.Sprintf(`
UPDATE %s
SET status = ?, worker_boot_id = NULL, locked_at = NULL, updated_at = ?
WHERE status = ? AND (worker_boot_id IS NULL OR worker_boot_id != ? OR locked_at <= ?)%s`, string(st.table), guard)
			res, err := conn.ExecContext(ctx, q, st.calm, nowStr, st.active, currentBootID, staleCutoff)
			if err != nil {
				return fmt.Errorf("recovery %s(%s): %w", st.table, st.active, err)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				report.RecoveredJobs += int(n)
			}
		}
		return nil
	})
	if err != nil {
		return report, err
	}

	for _, dir := range scanDirs {
		if _, statErr := os.Stat(dir); os.IsNotExist(statErr) {
			continue
		}
		walkErr := filepath.WalkDir(dir, func(path string, d fs.DirEntry, wErr error) error {
			if wErr != nil {
				return wErr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".part") {
				return nil
			}
			if rmErr := os.Remove(path); rmErr == nil {
				report.RemovedPartFiles++
			}
			return nil
		})
		if walkErr != nil {
			return report, fmt.Errorf("очищення .part у %s: %w", dir, walkErr)
		}
	}

	return report, nil
}
