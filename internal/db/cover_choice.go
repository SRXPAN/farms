package db

import (
	"context"
	"database/sql"
	"errors"
)

// ErrCoverChanged means that the video or its cover is no longer the one the choice was made for.
var ErrCoverChanged = errors.New("обкладинку вже змінено")

// SetCover points one video at its cover file, empty for no cover. seen is the row the caller has read: a render or
// another choice in between wins.
func (s *Store) SetCover(ctx context.Context, seen VariantView, cover string) error {
	text := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE variants SET cover_path=nullif(?,'') WHERE id=? AND coalesce(video_path,'')=? AND coalesce(cover_path,'')=?`,
			cover, seen.ID, text(seen.VideoPath), text(seen.CoverPath))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrCoverChanged, err)
		}
		return nil
	})
}
