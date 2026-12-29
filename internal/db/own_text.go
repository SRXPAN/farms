package db

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SetOwnPreset follows a changed text of an author to another length. A video that has a publication keeps its own.
func (s *Store) SetOwnPreset(ctx context.Context, variant, preset string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE variants SET duration_preset=? WHERE id=? AND recipe_id=? AND status='MUTATED'
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND `+takenPost+`)`, preset, variant, TopicRecipeID)
		return err
	})
}

// ReopenOwn makes a stopped video of an author editable. Only a new text calls it: the old picture is worth nothing.
func (s *Store) ReopenOwn(ctx context.Context, variant string, now time.Time) error {
	err := s.reopen(ctx, variant, now, `UPDATE variants SET status='MUTATED',updated_at=? WHERE id=? AND recipe_id=? AND status IN ('RENDERED','FAILED','QUARANTINE')
 AND NOT EXISTS(SELECT 1 FROM publications WHERE variant_id=variants.id AND `+takenPost+`)`, FormatTime(now), variant, TopicRecipeID)
	if errors.Is(err, errVariantState) {
		return nil // it is not stopped, or its post keeps it
	}
	return err
}

// ReleaseBackoff lets the next pass take a video at once: a person has asked for it, so there is nothing to wait for.
func (s *Store) ReleaseBackoff(ctx context.Context, variant string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `UPDATE variants SET next_retry_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?
 WHERE id=? AND status IN ('MUTATED','RENDERED') AND next_retry_at IS NOT NULL`, FormatTime(now), variant)
		return err
	})
}

// OwnStory finds the video already made of the same order: a second press or a restart never makes a twin.
func (s *Store) OwnStory(ctx context.Context, orderKey string) (string, error) {
	var id string
	err := s.reader.QueryRowContext(ctx, `SELECT v.id FROM variant_editorial e JOIN variants v ON v.id=e.variant_id
 WHERE e.order_key=? ORDER BY v.created_at DESC LIMIT 1`, orderKey).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}
