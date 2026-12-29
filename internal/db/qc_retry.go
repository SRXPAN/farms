package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

// MaxQCRepairs is also enforced inside the claim transaction across restarts.
const MaxQCRepairs = 2

// QCRepair is what one attempt changes in the montage. Script and LLM output stay as they are.
type QCRepair struct {
	Rejected   []string `json:"rejected_shots,omitempty"` // never used again in this video
	TargetLUFS *float64 `json:"target_lufs,omitempty"`    // corrected loudnorm target of the mix
	Revoice    bool     `json:"revoice,omitempty"`        // the saved narration itself is silent
	// The check of the finished file (0039): what it wanted, how good the video was and what is done about it.
	Reasons  []string `json:"reasons,omitempty"`
	Keys     []string `json:"keys,omitempty"`
	Score    int      `json:"score,omitempty"`
	Video    string   `json:"video_sha256,omitempty"`  // the file that is thrown away
	Captions float64  `json:"caption_share,omitempty"` // share of the subtitle size of the brand
	Redraw   bool     `json:"redraw,omitempty"`        // the drawn parts are made again
	Failed   string   `json:"failed,omitempty"`        // the montage of this attempt has broken down
}

// 0021 constrains qc_retry_count to a boolean. Keep that legacy marker and
// persist the exact, bounded repair history with the montage itself. Only an
// explicit storyboard edit may start a fresh round. A version that a person has
// put back is never made again without them.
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
 AND storyboard_hold=0 AND NOT `+returnedByHand+` AND EXISTS (SELECT 1 FROM brands b WHERE b.id=variants.brand_id AND b.qc_auto_retry=1)
 AND NOT EXISTS (SELECT 1 FROM publications WHERE variant_id=variants.id AND `+takenPost+`)`,
			report, script, string(raw), FormatTime(now), id, boot, MaxQCRepairs, MaxQCRepairs)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if queued = n == 1; queued {
			return dropFailed(ctx, c, id, now)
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

// spendRepair counts a broken montage as one of the automatic attempts, so a repair never hides a second row of
// retries behind it. It reports that no attempt is left. A first render keeps its own retries.
func spendRepair(ctx context.Context, c *sql.Conn, id, reason string) (bool, error) {
	var used int
	err := c.QueryRowContext(ctx, `UPDATE variants SET render_manifest=json_insert(render_manifest,'$.qc_repairs[#]',json_object('failed',?))
 WHERE id=? AND json_extract(render_manifest,'$.qc_rebuild')=1 AND json_type(render_manifest,'$.qc_repairs')='array'
 AND json_array_length(render_manifest,'$.qc_repairs')<? RETURNING json_array_length(render_manifest,'$.qc_repairs')`, reason, id, MaxQCRepairs).Scan(&used)
	if err == nil {
		return false, nil // one more attempt is allowed, and this is the last one
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	var rebuild bool
	err = c.QueryRowContext(ctx, `SELECT coalesce(json_extract(render_manifest,'$.qc_rebuild'),0) FROM variants WHERE id=?`, id).Scan(&rebuild)
	return rebuild, err
}
