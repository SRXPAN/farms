package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"farms/internal/models"
)

// The four states of an imported video. The schema card, the inspector and the studio show these
// and nothing else, so one video never looks finished in one place and broken in another.
const (
	SourceQueued     = "queued"
	SourceProcessing = "processing"
	SourceReady      = "ready"
	SourceFailed     = "failed"
)

// SourceSummary counts the imported videos by state.
type SourceSummary struct {
	Total        int `json:"total"`
	Queued       int `json:"queued"`
	Processing   int `json:"processing"`
	Ready        int `json:"ready"`
	Failed       int `json:"failed"`
	RetryOverdue int `json:"retry_overdue"`
}

// sourceState folds a database status into one honest state. A failed attempt returns the row to a
// calm checkpoint (PENDING or TRIAGED) with its error kept, so the error decides before the status.
func sourceState(s Source, now time.Time) (state string, overdue bool) {
	filled := func(v *string) bool { return v != nil && *v != "" }
	switch models.SourceStatus(s.Status) {
	case models.SourceDownloading, models.SourceTranscribing:
		return SourceProcessing, false
	case models.SourceFailed, models.SourceQuarantine:
		return SourceFailed, false
	}
	if filled(s.NextRetryAt) {
		at, err := ParseTime(*s.NextRetryAt)
		return SourceFailed, err == nil && at.Before(now)
	}
	if filled(s.ErrorCode) || filled(s.ErrorReason) {
		return SourceFailed, false
	}
	if models.SourceStatus(s.Status) == models.SourceClipped {
		return SourceReady, false
	}
	return SourceQueued, false
}

// SummarizeSources is the only aggregation of import states. Topic anchors are not imports.
func SummarizeSources(list []Source) SourceSummary {
	var sum SourceSummary
	for _, s := range list {
		if s.OriginPlatform == TopicOrigin {
			continue
		}
		sum.Total++
		switch s.State {
		case SourceProcessing:
			sum.Processing++
		case SourceReady:
			sum.Ready++
		case SourceFailed:
			sum.Failed++
		default:
			sum.Queued++
		}
		if s.RetryOverdue {
			sum.RetryOverdue++
		}
	}
	return sum
}

// ListImports returns the donor videos without the anchors of topics, newest first.
func (s *Store) ListImports(ctx context.Context) ([]Source, error) {
	all, err := s.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Source, 0, len(all))
	for _, src := range all {
		if src.OriginPlatform != TopicOrigin {
			out = append(out, src)
		}
	}
	return out, nil
}

// OverdueSources lists the imports whose automatic retry was due and never ran.
func (s *Store) OverdueSources(ctx context.Context, now time.Time) (map[string]bool, error) {
	return s.idSet(ctx, `SELECT id FROM sources WHERE origin_platform != ? AND status IN ('PENDING','TRIAGED')
 AND worker_boot_id IS NULL AND next_retry_at IS NOT NULL AND next_retry_at <= ?`, TopicOrigin, FormatTime(now))
}

// failedImport matches the rows sourceState calls failed. A row that is being processed never matches.
const failedImport = `origin_platform != ? AND worker_boot_id IS NULL AND status NOT IN ('DOWNLOADING','TRANSCRIBING')
 AND (status IN ('FAILED','QUARANTINE') OR error_code != '' OR error_reason != '' OR next_retry_at IS NOT NULL)
 AND id IN (SELECT value FROM json_each(?))`

// RetryFailedSources resets the given failed imports back to PENDING. Only the listed IDs change:
// the UI sends what it shows, never the whole database.
func (s *Store) RetryFailedSources(ctx context.Context, ids []string, now time.Time) (int64, error) {
	return s.changeImports(ctx, ids, func(list string) (string, []any) {
		return `UPDATE sources SET status='PENDING', retry_count=0, error_code=NULL, error_reason=NULL, next_retry_at=NULL,
 locked_at=NULL, updated_at=? WHERE ` + failedImport, []any{FormatTime(now), TopicOrigin, list}
	})
}

// DeleteFailedSources deletes the given failed imports that have no clips or variants.
func (s *Store) DeleteFailedSources(ctx context.Context, ids []string) (int64, error) {
	return s.changeImports(ctx, ids, func(list string) (string, []any) {
		return `DELETE FROM sources WHERE ` + failedImport +
			` AND NOT EXISTS (SELECT 1 FROM source_clips c WHERE c.source_id = sources.id)`, []any{TopicOrigin, list}
	})
}

func (s *Store) changeImports(ctx context.Context, ids []string, build func(list string) (string, []any)) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return 0, err
	}
	query, args := build(string(list))
	var changed int64
	err = s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		changed, err = res.RowsAffected()
		return err
	})
	return changed, err
}
