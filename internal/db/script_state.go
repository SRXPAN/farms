package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ScriptDraft is a script that waits for its author. Topic and donor drafts are the same thing here.
type ScriptDraft struct {
	VariantID   string
	BrandID     string
	SourceID    string
	SourceTitle string
	Origin      string // TopicOrigin or the platform of the donor
	ExternalID  string // the topic for TopicOrigin
	Script      string
	Preset      string
	UpdatedAt   string
	StartMs     int64
	EndMs       int64
}

const scriptDraftQ = `SELECT v.id,v.brand_id,s.id,s.title,s.origin_platform,s.external_id,v.script_json,v.duration_preset,v.updated_at,c.start_ms,c.end_ms
 FROM variants v JOIN source_clips c ON c.id=v.clip_id JOIN sources s ON s.id=c.source_id `

func (s *Store) scriptDrafts(ctx context.Context, tail string) ([]ScriptDraft, error) {
	rows, err := s.reader.QueryContext(ctx, scriptDraftQ+tail)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScriptDraft{}
	for rows.Next() {
		var d ScriptDraft
		if err := rows.Scan(&d.VariantID, &d.BrandID, &d.SourceID, &d.SourceTitle, &d.Origin, &d.ExternalID, &d.Script, &d.Preset,
			&d.UpdatedAt, &d.StartMs, &d.EndMs); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ScriptDrafts is the only list of drafts: the text is written and nothing goes on without its author.
func (s *Store) ScriptDrafts(ctx context.Context) ([]ScriptDraft, error) {
	return s.scriptDrafts(ctx, `WHERE v.storyboard_hold=1 AND v.status='MUTATED' ORDER BY v.updated_at DESC,v.id DESC`)
}

// LastScripts returns the newest written script of every brand, whatever happened to its video.
func (s *Store) LastScripts(ctx context.Context) ([]ScriptDraft, error) {
	return s.scriptDrafts(ctx, `WHERE v.id IN (SELECT id FROM (SELECT id,row_number() OVER (PARTITION BY brand_id ORDER BY updated_at DESC,id DESC) n
 FROM variants WHERE coalesce(json_extract(script_json,'$.hook_text'),'')!='') WHERE n=1)`)
}

// ScriptWork is a script written by any process that shares the database.
type ScriptWork struct {
	VariantID, BrandID, SourceID, Title, LockedAt string
}

// ScriptInFlight finds a claimed script. A claim older than the longest call belongs to a dead process.
func (s *Store) ScriptInFlight(ctx context.Context, now time.Time) (*ScriptWork, error) {
	var w ScriptWork
	err := s.reader.QueryRowContext(ctx, `SELECT v.id,v.brand_id,s.id,s.title,v.locked_at
 FROM variants v JOIN source_clips c ON c.id=v.clip_id JOIN sources s ON s.id=c.source_id
 WHERE v.status='MUTATING' AND v.locked_at>=? ORDER BY v.locked_at DESC LIMIT 1`, FormatTime(now.Add(-30*time.Minute))).
		Scan(&w.VariantID, &w.BrandID, &w.SourceID, &w.Title, &w.LockedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &w, err
}

// freeClip matches the cut fragments no video was made from. A deleted video counts as made.
const freeClip = `c.status='READY' AND coalesce(c.clip_path,'')!='' AND NOT EXISTS(SELECT 1 FROM variants v WHERE v.clip_id=c.id)
 AND NOT EXISTS(SELECT 1 FROM removed_videos r WHERE r.clip_id=c.id)`

// DonorClips counts the ready and the free fragments of every source.
func (s *Store) DonorClips(ctx context.Context) (map[string][2]int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT c.source_id,count(*),coalesce(sum(`+freeClip+`),0) FROM source_clips c
 WHERE c.status='READY' GROUP BY c.source_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][2]int{}
	for rows.Next() {
		var id string
		var n [2]int
		if err := rows.Scan(&id, &n[0], &n[1]); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// FreeClips lists the free fragments of a donor, the strongest opening first.
func (s *Store) FreeClips(ctx context.Context, sourceID string) ([]SourceClip, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT c.id,c.source_id,c.start_ms,c.end_ms,c.recipe_id,c.clip_path,c.transcript_path,
 c.hook_score,c.status,c.retry_count,c.created_at,c.updated_at FROM source_clips c
 WHERE c.source_id=? AND `+freeClip+` ORDER BY coalesce(c.hook_score,0) DESC,c.start_ms`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SourceClip
	for rows.Next() {
		c, err := scanClip(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateDonorDraft saves a written donor script on hold together with its CTA slot.
func (s *Store) CreateDonorDraft(ctx context.Context, v Variant, cta VideoCTA, now time.Time) (Variant, error) {
	ts := FormatTime(now)
	v.ID = "var_" + shortHashHex(v.ClipID+":"+v.BrandID, 10)
	v.Status, v.CreatedAt, v.UpdatedAt = "MUTATED", ts, ts
	if v.TemplateID == "" {
		v.TemplateID = "default"
	}
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,hook_type,voice_id,template_id,
 script_json,status,storyboard_hold,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,'MUTATED',1,?,?)`,
			v.ID, v.ClipID, v.BrandID, v.RecipeID, v.Language, v.HookType, v.VoiceID, v.TemplateID, v.ScriptJSON, ts, ts); err != nil {
			return err
		}
		return saveCTA(ctx, c, v.ID, v.BrandID, cta)
	})
	return v, err
}

const heldDonor = ` WHERE id=? AND updated_at=? AND status='MUTATED' AND storyboard_hold=1 AND recipe_id!='topic_autopilot' RETURNING id`

// SaveDonorScript keeps an edited donor draft on hold.
func (s *Store) SaveDonorScript(ctx context.Context, before Variant, script string, now time.Time) error {
	return s.updateVariantStep(ctx, `UPDATE variants SET script_json=?,updated_at=?`+heldDonor, script, FormatTime(now), before.ID, before.UpdatedAt)
}

// ReleaseDonorDraft lets the usual stages finish an approved donor draft.
func (s *Store) ReleaseDonorDraft(ctx context.Context, before Variant, now time.Time) error {
	return s.updateVariantStep(ctx, `UPDATE variants SET storyboard_hold=0,next_retry_at=NULL,updated_at=?`+heldDonor, FormatTime(now), before.ID, before.UpdatedAt)
}
