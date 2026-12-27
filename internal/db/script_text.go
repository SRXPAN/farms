package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ScriptText is the editorial side of a script that does not need footage to be read. A video without
// this row was written by the old route.
type ScriptText struct {
	OrderKey string // the order it was written for: a restart takes this text instead of a new one
	Approved bool   // only footage is missing
	Review   string // JSON of the editor's report
	Previous string // the last confirmed script while an edit waits for approval
}

// ScriptText returns nil for a video of the old route.
func (s *Store) ScriptText(ctx context.Context, variantID string) (*ScriptText, error) {
	var t ScriptText
	err := s.reader.QueryRowContext(ctx, "SELECT order_key,approved,review,previous FROM variant_editorial WHERE variant_id=?", variantID).
		Scan(&t.OrderKey, &t.Approved, &t.Review, &t.Previous)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func addScriptText(ctx context.Context, c *sql.Conn, id string, t *ScriptText) error {
	if t == nil {
		return nil
	}
	_, err := c.ExecContext(ctx, "INSERT INTO variant_editorial(variant_id,order_key,approved,review,previous) VALUES(?,?,?,?,?)",
		id, t.OrderKey, t.Approved, t.Review, t.Previous)
	return err
}

func saveScriptText(ctx context.Context, c *sql.Conn, id string, t *ScriptText) error {
	if t == nil {
		return nil
	}
	var saved string
	return c.QueryRowContext(ctx, "UPDATE variant_editorial SET approved=?,review=?,previous=? WHERE variant_id=? RETURNING variant_id",
		t.Approved, t.Review, t.Previous, id).Scan(&saved)
}

// ApproveScript confirms the exact text its author has read. The script stays held until it gets footage.
func (s *Store) ApproveScript(ctx context.Context, before Variant, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var id string
		if err := c.QueryRowContext(ctx, `UPDATE variants SET updated_at=?,error_code=NULL,error_reason=NULL
 WHERE id=? AND updated_at=? AND script_json=? AND status='MUTATED'
 AND storyboard_hold=1 RETURNING id`, FormatTime(now), before.ID, before.UpdatedAt, before.ScriptJSON).Scan(&id); err != nil {
			return err
		}
		return c.QueryRowContext(ctx, "UPDATE variant_editorial SET approved=1,previous='' WHERE variant_id=? RETURNING variant_id", id).Scan(&id)
	})
}

// NoteScript keeps the reason why an approved text got no footage. The text and its revision do not change.
func (s *Store) NoteScript(ctx context.Context, id, reason string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE variants SET error_reason=? WHERE id=? AND status='MUTATED' AND storyboard_hold=1", reason, id)
		return err
	})
}

// ApprovedScripts lists the approved texts of one order that still have no footage, the oldest first.
func (s *Store) ApprovedScripts(ctx context.Context, orderKey string) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT v.id FROM variant_editorial e JOIN variants v ON v.id=e.variant_id
 WHERE e.approved=1 AND e.order_key=? AND v.status='MUTATED' AND v.storyboard_hold=1
 AND json_extract(v.script_json,'$.shot_ids[0]') IS NULL ORDER BY v.created_at,v.id`, orderKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// SetTopicGenre sets how the scheduled videos of a topic are written. An empty genre is the old route.
func (s *Store) SetTopicGenre(ctx context.Context, topicID, genre string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if genre == "" {
			_, err := c.ExecContext(ctx, "DELETE FROM topic_editorial WHERE topic_id=?", topicID)
			return err
		}
		_, err := c.ExecContext(ctx, "INSERT INTO topic_editorial(topic_id,genre) VALUES(?,?) ON CONFLICT(topic_id) DO UPDATE SET genre=excluded.genre", topicID, genre)
		return err
	})
}

// ClientShotTags returns the footage wishes of the client a video is made for.
func (s *Store) ClientShotTags(ctx context.Context, variantID string) (string, error) {
	var tags string
	err := s.reader.QueryRowContext(ctx, "SELECT coalesce(c.shot_tags,'') FROM variants v LEFT JOIN channel_campaigns c ON c.id=v.campaign_id WHERE v.id=?", variantID).Scan(&tags)
	return tags, err
}

// ScriptWaits reports a text of this order that waits for its author: nobody has read it, or its shots need
// a decision.
func (s *Store) ScriptWaits(ctx context.Context, orderKey string) (bool, error) {
	var waits bool
	err := s.reader.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM variant_editorial e JOIN variants v ON v.id=e.variant_id
 WHERE (e.approved=0 OR json_extract(v.script_json,'$.scenes[0].pick') IS NOT NULL) AND e.order_key=? AND v.status='MUTATED' AND v.storyboard_hold=1)`, orderKey).Scan(&waits)
	return waits, err
}
