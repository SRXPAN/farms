package db

import (
	"context"
	"database/sql"
	"time"

	"farms/internal/cloudart"
)

// CloudPick makes one trial drawing the character. After the first drawing of the set it does not change any more.
func (s *Store) CloudPick(ctx context.Context, id, call string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, `UPDATE cloud_orders SET base_sha=(SELECT sha256 FROM cloud_calls WHERE id=? AND order_id=cloud_orders.id AND part='trial' AND state='DONE'),
 neck=0,neck_x=0,neck_y=0,note='',updated_at=? WHERE id=? AND state IN ('PICK','STOPPED') AND EXISTS(SELECT 1 FROM cloud_calls WHERE id=? AND order_id=cloud_orders.id AND part='trial' AND state='DONE')
 AND NOT EXISTS(SELECT 1 FROM cloud_calls WHERE order_id=cloud_orders.id AND part<>'trial' AND spent=1)`, call, FormatTime(now.UTC()), id, call)
	})
}

// CloudDrop leaves a ready drawing out of the set or takes it back. The layers are cut again.
func (s *Store) CloudDrop(ctx context.Context, id, call string, drop bool, now time.Time) error {
	fit, from := "", "drop"
	if drop {
		fit, from = "drop", "ok"
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if err := one(ctx, c, "UPDATE cloud_calls SET fit=? WHERE id=? AND order_id=? AND state='DONE' AND fit=?", fit, call, id, from); err != nil {
			return err
		}
		return recut(ctx, c, id, now)
	})
}

func recut(ctx context.Context, c *sql.Conn, id string, now time.Time) error {
	return one(ctx, c, "UPDATE cloud_orders SET state='CHECK',note='',updated_at=? WHERE id=? AND state IN ('REVIEW','DONE','STOPPED') AND base_sha IS NOT NULL",
		FormatTime(now.UTC()), id)
}

// CloudNeck moves the line between the head and the body. 0 lets the program find it.
func (s *Store) CloudNeck(ctx context.Context, id string, y int, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if err := recut(ctx, c, id, now); err != nil {
			return err
		}
		return one(ctx, c, "UPDATE cloud_orders SET neck=? WHERE id=?", y, id)
	})
}

// CloudFinish links the order with the edition that has just been put into the library.
func (s *Store) CloudFinish(ctx context.Context, id, edition string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, `UPDATE cloud_orders SET state='DONE',edition=?,note='',updated_at=? WHERE id=? AND state='REVIEW'
 AND EXISTS(SELECT 1 FROM art_library a WHERE a.brand_id=cloud_orders.brand_id AND a.digest=?)`, edition, FormatTime(now.UTC()), id, edition)
	})
}

// CloudDelete removes an order on which the provider does not work any more. Editions in the library stay.
func (s *Store) CloudDelete(ctx context.Context, id string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, `DELETE FROM cloud_orders WHERE id=? AND state IN ('DRAFT','PICK','REVIEW','DONE','STOPPED')
 AND NOT EXISTS(SELECT 1 FROM cloud_calls WHERE order_id=cloud_orders.id AND state IN ('SENDING','SENT','UNKNOWN'))`, id)
	})
}

// NextEdition is the revision number a new pack of a character takes in a brand.
func (s *Store) NextEdition(ctx context.Context, brand, character string) (int, error) {
	var n int
	err := s.reader.QueryRowContext(ctx, "SELECT coalesce(max(edition),0)+1 FROM art_library WHERE brand_id=? AND character=?", brand, character).Scan(&n)
	return n, err
}

var _ cloudart.Store = (*Store)(nil)
