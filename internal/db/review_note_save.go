package db

import (
	"context"
	"database/sql"
	"errors"
)

// ErrNoteChanged means that the notes were saved somewhere else after the caller had read them.
var ErrNoteChanged = errors.New("позначки вже змінено")

// SaveReviewNoteOver writes the notes only over the ones the person has seen. base is their updated_at, empty when
// there were none.
func (s *Store) SaveReviewNoteOver(ctx context.Context, n VariantReviewNote, base string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var saved string
		err := c.QueryRowContext(ctx, `SELECT updated_at FROM variant_review_notes WHERE brand_id=? AND variant_id=? AND revision=?`,
			n.BrandID, n.VariantID, n.Revision).Scan(&saved)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if base != saved {
			return ErrNoteChanged
		}
		_, err = c.ExecContext(ctx, `INSERT INTO variant_review_notes(brand_id,variant_id,revision,cues_json,bookmarks_json,checks_json,updated_at)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(brand_id,variant_id,revision) DO UPDATE SET cues_json=excluded.cues_json,
 bookmarks_json=excluded.bookmarks_json,checks_json=excluded.checks_json,updated_at=excluded.updated_at`,
			n.BrandID, n.VariantID, n.Revision, n.CuesJSON, n.BookmarksJSON, n.ChecksJSON, n.UpdatedAt)
		return err
	})
}
