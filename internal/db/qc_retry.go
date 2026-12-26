package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// MaxQCRepairs is also enforced inside the claim transaction across restarts.
const MaxQCRepairs = 2

// QCRepair is what one attempt changes in the montage. Script and LLM output stay as they are.
type QCRepair struct {
	Rejected   []string `json:"rejected_shots,omitempty"` // never used again in this video
	TargetLUFS *float64 `json:"target_lufs,omitempty"`    // corrected loudnorm target of the mix
	Revoice    bool     `json:"revoice,omitempty"`        // the saved narration itself is silent
}

// 0021 constrains qc_retry_count to a boolean. Keep that legacy marker and
// persist the exact, bounded repair history with the montage itself. Only an
// explicit storyboard edit may start a fresh round.
func (s *Store) QueueQCRebuild(ctx context.Context, id, boot, script, report string, now time.Time, repair QCRepair) (bool, error) {
	raw, err := json.Marshal(repair)
	if err != nil {
		return false, err
	}
	var queued bool
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE variants SET status='MUTATED',qc_retry_count=1,
 qc_status='PENDING',qc_report=?,script_json=?,
 render_manifest=json_object('qc_rebuild',json('true'),'qc_repairs',
 json_insert(coalesce(json_extract(render_manifest,'$.qc_repairs'), '[]'),'$[#]',json(?))),
 video_path=NULL,cover_path=NULL,duration_sec=NULL,tts_duration_sec=NULL,
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status='VALIDATING' AND worker_boot_id=? AND locked_at IS NOT NULL
 AND coalesce(json_array_length(render_manifest,'$.qc_repairs'),qc_retry_count*?)<?
 AND storyboard_hold=0 AND EXISTS (SELECT 1 FROM brands b WHERE b.id=variants.brand_id AND b.qc_auto_retry=1)
 AND NOT EXISTS (SELECT 1 FROM publications p WHERE p.variant_id=variants.id AND p.status!='SUPERSEDED')`,
			report, script, string(raw), FormatTime(now), id, boot, MaxQCRepairs, MaxQCRepairs)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		queued = n == 1
		if err != nil || queued {
			return err
		}
		// A stale worker must not fall through to CompleteVariantQC and
		// overwrite a new owner's validation with an obsolete report.
		var ours bool
		if err := c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variants
 WHERE id=? AND status='VALIDATING' AND worker_boot_id=? AND locked_at IS NOT NULL)`, id, boot).Scan(&ours); err != nil {
			return err
		}
		if !ours {
			return errVariantState
		}
		return nil
	})
	return queued, err
}
