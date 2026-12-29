package db

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"farms/internal/models"
	"farms/internal/verdict"
)

// How a decision became an approval.
const (
	ApprovedAuto   = "auto"
	ApprovedManual = "manual"
	ApprovedForce  = "force"
)

var (
	// ErrDecisionStale is a check of another version of the video.
	ErrDecisionStale = errors.New("ролик змінився після перевірки. Перевірте його ще раз")
	// ErrDecisionStop is a video the check has stopped.
	ErrDecisionStop = errors.New("контроль зупинив цей ролик. Виправте його або підтвердьте схвалення окремо")
)

// Decision is the check of one finished file. The three fingerprints say what exactly was checked.
type Decision struct {
	ID        int64           `json:"id"`
	VariantID string          `json:"variant_id"`
	Video     string          `json:"video_sha256"`
	Script    string          `json:"script_sha256"`
	Evidence  string          `json:"evidence_sha256,omitempty"`
	Rules     string          `json:"rules"`
	State     string          `json:"state"`
	Score     int             `json:"score"`
	Checked   int             `json:"checked"`
	Report    json.RawMessage `json:"report"`
	Approval  string          `json:"approval,omitempty"`
	CreatedAt string          `json:"created_at"`
}

// TextHash is the fingerprint of a stored text. An empty text has none.
func TextHash(text string) string {
	if text == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

type rowReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func latestDecision(ctx context.Context, r rowReader, id string) (*Decision, error) {
	var d Decision
	var report string
	err := r.QueryRowContext(ctx, `SELECT id,variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at
 FROM video_decisions WHERE variant_id=? ORDER BY id DESC LIMIT 1`, id).
		Scan(&d.ID, &d.VariantID, &d.Video, &d.Script, &d.Evidence, &d.Rules, &d.State, &d.Score, &d.Checked, &report, &d.Approval, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	d.Report = json.RawMessage(report)
	return &d, err
}

// VideoDecision returns the last check of a video, nil when nobody has checked it.
func (s *Store) VideoDecision(ctx context.Context, id string) (*Decision, error) {
	return latestDecision(ctx, s.reader, id)
}

// VideoDecisions lists the checks of a video, the newest first.
func (s *Store) VideoDecisions(ctx context.Context, id string) ([]Decision, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id,variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at
 FROM video_decisions WHERE variant_id=? ORDER BY id DESC LIMIT 20`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Decision{}
	for rows.Next() {
		var d Decision
		var report string
		if err := rows.Scan(&d.ID, &d.VariantID, &d.Video, &d.Script, &d.Evidence, &d.Rules, &d.State, &d.Score, &d.Checked, &report, &d.Approval, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.Report = json.RawMessage(report)
		out = append(out, d)
	}
	return out, rows.Err()
}

// textsOf reads the fingerprints of the script and the evidence a video has now.
func textsOf(ctx context.Context, r rowReader, id string) (script, evidence string, err error) {
	var text, proof string
	err = r.QueryRowContext(ctx, `SELECT v.script_json,coalesce(e.evidence,'') FROM variants v
 LEFT JOIN variant_research e ON e.variant_id=v.id WHERE v.id=?`, id).Scan(&text, &proof)
	return TextHash(text), TextHash(proof), err
}

// VideoTexts returns the fingerprints a check has to be bound to.
func (s *Store) VideoTexts(ctx context.Context, id string) (script, evidence string, err error) {
	return textsOf(ctx, s.reader, id)
}

func addDecision(ctx context.Context, c *sql.Conn, d Decision, now time.Time) error {
	if len(d.Report) == 0 {
		d.Report = json.RawMessage("{}")
	}
	_, err := c.ExecContext(ctx, `INSERT INTO video_decisions(variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?)`, d.VariantID, d.Video, d.Script, d.Evidence, d.Rules, d.State, d.Score, d.Checked, string(d.Report), d.Approval, FormatTime(now))
	return err
}

// Completion is the end of one check of a video.
type Completion struct {
	QC       string // QCPassed or QCFailed
	Approve  bool   // the policy of the brand and everything measured allow it
	Report   string
	Duration float64
	Decision *Decision // nil for the videos of the old route
	Boot     string    // the worker that claimed the check, empty skips the comparison
}

// CompleteReview stores the verdict and moves VALIDATING to READY or REVIEW_BUFFER. A video by its genre or with
// checked sources is READY only with a complete good decision about this very version and with the permission of
// the owner. When the script or the evidence changed during the check, the video goes back to be checked again.
func (s *Store) CompleteReview(ctx context.Context, id string, c Completion, now time.Time) (string, error) {
	target := string(models.VariantReviewBuffer)
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		stale := false
		if c.Decision != nil {
			script, evidence, err := textsOf(ctx, conn, id)
			if err != nil {
				return err
			}
			stale = script != c.Decision.Script || evidence != c.Decision.Evidence
		}
		if stale {
			target = string(models.VariantRendered)
			return backToCheck(ctx, conn, id, c.Boot, now)
		}
		if c.Approve && c.QC == QCPassed {
			allowed, err := mayApprove(ctx, conn, id, c.Decision)
			if err != nil {
				return err
			}
			if allowed {
				target = string(models.VariantReady)
			}
		}
		if err := finishQC(ctx, conn, id, target, c, now); err != nil {
			return err
		}
		if c.Decision == nil {
			return nil
		}
		d := *c.Decision
		if d.VariantID = id; target == string(models.VariantReady) {
			d.Approval = ApprovedAuto
		}
		return addDecision(ctx, conn, d, now)
	})
	return target, err
}

// checkedClone finds the translated copy of a video whose text was checked. The check of the first video says
// nothing about the new text, so a person reads it.
const checkedClone = `EXISTS(SELECT 1 FROM variant_replications r JOIN variants o ON o.id=r.source_variant_id WHERE r.target_variant_id=v.id
  AND (coalesce(json_extract(o.script_json,'$.genre'),'')!='' OR EXISTS(SELECT 1 FROM variant_research WHERE variant_id=o.id)))`

// CheckedClone reports such a copy.
func (s *Store) CheckedClone(ctx context.Context, id string) (found bool, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT "+checkedClone+" FROM variants v WHERE v.id=?", id).Scan(&found)
	return found, err
}

func mayApprove(ctx context.Context, conn *sql.Conn, id string, d *Decision) (bool, error) {
	var edited, permitted, returned bool
	err := conn.QueryRowContext(ctx, `SELECT `+returnedByHand+`,
 EXISTS(SELECT 1 FROM variant_research WHERE variant_id=v.id) OR EXISTS(SELECT 1 FROM variant_editorial WHERE variant_id=v.id)
  OR coalesce(json_extract(v.script_json,'$.genre'),'')!='' OR `+checkedClone+`,
 coalesce((SELECT auto_editor FROM studio_brand_settings WHERE brand_id=v.brand_id),0) FROM variants v WHERE v.id=?`, id).Scan(&returned, &edited, &permitted)
	if returned {
		return false, err
	}
	if err != nil || !edited {
		return err == nil && (d == nil || d.State == verdict.Ready), err
	}
	return permitted && d != nil && d.State == verdict.Ready && d.Checked == 100 && d.Video != "", nil
}

func backToCheck(ctx context.Context, conn *sql.Conn, id, boot string, now time.Time) error {
	var got string
	err := conn.QueryRowContext(ctx, `UPDATE variants SET status='RENDERED',worker_boot_id=NULL,locked_at=NULL,updated_at=?
 WHERE id=? AND status='VALIDATING' AND (?3='' OR worker_boot_id=?3) RETURNING id`, FormatTime(now), id, boot).Scan(&got)
	if errors.Is(err, sql.ErrNoRows) {
		return errVariantState
	}
	return err
}

// returnedByHand marks an earlier version that a person has put back (SwitchRevision).
const returnedByHand = `coalesce(iif(json_valid(qc_report),json_extract(qc_report,'$.returned'),0),0)`

// finishQC writes the verdict of the file. A failed video never permanently consumes a brand CTA rotation slot.
func finishQC(ctx context.Context, conn *sql.Conn, id, target string, c Completion, now time.Time) error {
	var brandID string
	var ctaRotate, ctaCounted int
	err := conn.QueryRowContext(ctx, `
UPDATE variants
SET status = ?1, qc_status = ?2, qc_report = iif(`+returnedByHand+`,json_set(?3,'$.returned',json('true')),?3), duration_sec = COALESCE(NULLIF(?4, 0), duration_sec),
    worker_boot_id = NULL, locked_at = NULL, error_code = NULL, error_reason = NULL, updated_at = ?5
WHERE id = ?6 AND status = 'VALIDATING' AND (?7='' OR worker_boot_id=?7)
RETURNING brand_id, cta_rotate, cta_slot_counted`,
		target, c.QC, c.Report, c.Duration, FormatTime(now), id, c.Boot).Scan(&brandID, &ctaRotate, &ctaCounted)
	if errors.Is(err, sql.ErrNoRows) {
		return errVariantState
	}
	if err != nil || c.QC != QCPassed || ctaRotate != 1 || ctaCounted != 0 {
		return err
	}
	if _, err := conn.ExecContext(ctx, `UPDATE brands SET cta_slot = cta_slot + 1 WHERE id = ?`, brandID); err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, `UPDATE variants SET cta_slot_counted = 1 WHERE id = ?`, id)
	return err
}

// ApproveReviewed is the decision of a person. It is bound to the check the person has seen: a newer version needs
// another look, and an approval that names no check is refused once there is one. A stopped video needs an explicit confirmation, and no confirmation replaces the rights.
func (s *Store) ApproveReviewed(ctx context.Context, id string, now time.Time, force bool, seen int64) error {
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		d, err := latestDecision(ctx, conn, id)
		if err != nil {
			return err
		}
		if d != nil {
			script, evidence, err := textsOf(ctx, conn, id)
			if err != nil {
				return err
			}
			if script != d.Script || evidence != d.Evidence || seen != d.ID {
				return ErrDecisionStale
			}
			if d.State == verdict.Stop && !force {
				return fmt.Errorf("%w. Оцінка %d зі 100", ErrDecisionStop, d.Score)
			}
		} else if seen != 0 {
			return ErrDecisionStale
		}
		var qcStatus string
		err = conn.QueryRowContext(ctx, `
UPDATE variants SET status = 'READY', updated_at = ?1
WHERE id = ?2 AND status = 'REVIEW_BUFFER' AND storyboard_hold=0 AND COALESCE(video_path,'')!=''
 AND (qc_status='PASSED' OR (qc_status='FAILED' AND ?3)) RETURNING qc_status`, FormatTime(now), id, force).Scan(&qcStatus)
		if errors.Is(err, sql.ErrNoRows) {
			return errVariantState
		}
		if err != nil || d == nil {
			return err
		}
		how := ApprovedManual
		if force && (d.State == verdict.Stop || qcStatus == QCFailed) {
			how = ApprovedForce
		}
		_, err = conn.ExecContext(ctx, "UPDATE video_decisions SET approval=? WHERE id=?", how, d.ID)
		return err
	})
	if !force && errors.Is(err, errVariantState) {
		return errors.New("потрібен готовий ролик із завершеним QC. Для відхиленого ролика потрібне явне підтвердження")
	}
	return err
}
