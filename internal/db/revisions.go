package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrRevisionChanged is a video that is no longer the one the author has looked at, or one that is in work, planned
// or published.
var ErrRevisionChanged = errors.New("ролик уже змінився, він у роботі або має публікацію. Оновіть сторінку. Заплановану публікацію спершу зніміть із розкладу в календарі")

// RevisionRow is everything the base knows about one version of a video. The files are kept beside it.
type RevisionRow struct {
	Script    string       `json:"script_json"`
	Hook      string       `json:"hook_type"`
	Voice     string       `json:"voice_id"`
	Template  string       `json:"template_id"`
	Preset    string       `json:"duration_preset"`
	VoiceSec  *float64     `json:"tts_duration_sec,omitempty"`
	Seconds   *float64     `json:"duration_sec,omitempty"`
	CTA       bool         `json:"cta_applied"`
	Offer     string       `json:"resolved_offer_url"`
	Manifest  string       `json:"render_manifest"`
	Editorial *RevisionLaw `json:"editorial,omitempty"`

	Video, Cover, Status, UpdatedAt string `json:"-"`
	Held, Published                 bool   `json:"-"`
}

// RevisionLaw is the editorial side of the script of a version.
type RevisionLaw struct {
	Approved bool   `json:"approved"`
	Review   string `json:"review"`
	Previous string `json:"previous"`
}

// Draft is a text that has no film yet.
func (r RevisionRow) Draft() bool { return r.Status == "MUTATED" && r.Held }

// Replaceable says whether another version may take the place of this one. No worker holds it and nobody has planned it.
func (r RevisionRow) Replaceable() bool {
	return !r.Published && (r.Status == "REVIEW_BUFFER" || r.Status == "READY" || r.Status == "FAILED" || r.Draft())
}

// RevisionRow reads the present version of a video in one look.
func (s *Store) RevisionRow(ctx context.Context, id string) (RevisionRow, error) {
	var r RevisionRow
	var approved sql.NullBool
	var review, previous sql.NullString
	err := s.reader.QueryRowContext(ctx, `SELECT v.script_json,v.hook_type,v.voice_id,v.template_id,v.duration_preset,v.tts_duration_sec,v.duration_sec,
 v.cta_applied,v.resolved_offer_url,v.render_manifest,coalesce(v.video_path,''),coalesce(v.cover_path,''),v.status,v.updated_at,v.storyboard_hold,
 EXISTS(SELECT 1 FROM publications WHERE variant_id=v.id AND `+takenPost+`),e.approved,e.review,e.previous
 FROM variants v LEFT JOIN variant_editorial e ON e.variant_id=v.id WHERE v.id=?`, id).
		Scan(&r.Script, &r.Hook, &r.Voice, &r.Template, &r.Preset, &r.VoiceSec, &r.Seconds, &r.CTA, &r.Offer, &r.Manifest,
			&r.Video, &r.Cover, &r.Status, &r.UpdatedAt, &r.Held, &r.Published, &approved, &review, &previous)
	if err == nil && approved.Valid {
		r.Editorial = &RevisionLaw{Approved: approved.Bool, Review: review.String, Previous: previous.String}
	}
	return r, err
}

// SwitchRevision puts another version in the place of the present one. A film waits for a new check and for the word
// of a person: the old check and the old approval belong to another file. A version without a film is a held draft.
// The mark in the report stays through every check of this film: only a person approves it, whatever the brand allows.
// The callback changes the files that cannot get a new name. When it fails, the base stays as it was.
func (s *Store) SwitchRevision(ctx context.Context, id string, now RevisionRow, to RevisionRow, at time.Time, files func() error) error {
	status, held := "REVIEW_BUFFER", 0
	if to.Video == "" {
		status, held = "MUTATED", 1
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		// The one repair of a failed check counts as used: the author wants this very film, not another one.
		res, err := c.ExecContext(ctx, `UPDATE variants SET script_json=?,hook_type=?,voice_id=?,template_id=?,duration_preset=?,tts_duration_sec=?,duration_sec=?,
 cta_applied=?,resolved_offer_url=?,render_manifest=?,video_path=nullif(?,''),cover_path=nullif(?,''),status=?,storyboard_hold=?,qc_status='PENDING',qc_report='{"returned":true}',
 qc_retry_count=1,retry_count=0,next_retry_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND updated_at=? AND script_json=? AND status=? AND storyboard_hold=? AND coalesce(video_path,'')=? AND coalesce(cover_path,'')=? AND worker_boot_id IS NULL
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND `+takenPost+`)`,
			to.Script, to.Hook, to.Voice, to.Template, to.Preset, to.VoiceSec, to.Seconds, to.CTA, to.Offer, to.Manifest, to.Video, to.Cover, status, held,
			FormatTime(at), id, now.UpdatedAt, now.Script, now.Status, now.Held, now.Video, now.Cover)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, ErrRevisionChanged)
		}
		if err := dropFailed(ctx, c, id, at); err != nil {
			return err
		}
		if e := to.Editorial; e != nil {
			if _, err := c.ExecContext(ctx, "UPDATE variant_editorial SET approved=?,review=?,previous=? WHERE variant_id=?", e.Approved, e.Review, e.Previous, id); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(ctx, "UPDATE video_decisions SET approval='' WHERE id=(SELECT max(id) FROM video_decisions WHERE variant_id=?)", id); err != nil {
			return err
		}
		return files()
	})
}
