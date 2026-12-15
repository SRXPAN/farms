package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"time"
)

type TrackerEvent struct {
	Seq   int64  `json:"seq"`
	Slug  string `json:"slug"`
	Kind  string `json:"kind"`
	Click string `json:"click_id"`
	Tx    string `json:"tx_id"`
	Cents int64  `json:"amount_cents"`
	At    string `json:"occurred_at"`
}

var slugPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var partnerHash = regexp.MustCompile("^[a-f0-9]{64}$")

func (s *Store) TrackerCursor(ctx context.Context, origin string) (int64, error) {
	var seq int64
	err := s.reader.QueryRowContext(ctx, "SELECT seq FROM tracker_cursor WHERE origin=?", origin).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func (s *Store) TrackerFailed(ctx context.Context, origin string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE tracker_cursor SET incomplete=1 WHERE origin=?", origin)
		return err
	})
}

// Preserve unmatched slugs after a restore. Revenue is attributed only through a matching public publication.
func (s *Store) MirrorPage(ctx context.Context, origin string, after int64, batch []TrackerEvent, more bool, now time.Time) error {
	if len(batch) > 100 || more && len(batch) == 0 {
		return fmt.Errorf("invalid tracker page")
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if _, err := c.ExecContext(ctx, `INSERT OR IGNORE INTO tracker_cursor(origin,seq) VALUES(?,0)`, origin); err != nil {
			return err
		}
		seq := after
		for _, e := range batch {
			at, err := time.Parse(time.RFC3339Nano, e.At)
			if err != nil || at.After(now.Add(5*time.Minute)) || at.Year() < 2020 || e.Seq <= seq || e.Seq > 9007199254740991 ||
				!slugPattern.MatchString(e.Slug) || !slugPattern.MatchString(e.Click) {
				return fmt.Errorf("invalid tracker event")
			}
			switch e.Kind {
			case "click":
				if e.Tx != e.Click || e.Cents != 0 {
					return fmt.Errorf("invalid click")
				}
			case "conversion", "refund":
				if !partnerHash.MatchString(e.Tx) || e.Cents < 1 || e.Cents > 100000000 {
					return fmt.Errorf("invalid amount or reference")
				}
				var match int
				err = c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tracker_events WHERE origin=? AND slug=? AND click_id=?
     AND ((?='conversion' AND kind='click' AND tx_id=?) OR (?='refund' AND kind='conversion' AND tx_id=? AND amount_cents=?)))`,
					origin, e.Slug, e.Click, e.Kind, e.Click, e.Kind, e.Tx, e.Cents).Scan(&match)
				if err != nil || match != 1 {
					return fmt.Errorf("unmatched tracker event")
				}
			default:
				return fmt.Errorf("invalid tracker kind")
			}
			if _, err = c.ExecContext(ctx, `INSERT INTO tracker_events VALUES(?,?,?,?,?,?,?,?)`, origin, e.Seq, e.Slug, e.Kind, e.Click, e.Tx, e.Cents, FormatTime(at)); err != nil {
				return err
			}
			seq = e.Seq
		}
		r, err := c.ExecContext(ctx, `UPDATE tracker_cursor SET seq=?,incomplete=?,synced_at=CASE WHEN ? THEN synced_at ELSE ? END WHERE origin=? AND seq=?`, seq, more, more, FormatTime(now), origin, after)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fmt.Errorf("tracker cursor changed")
		}
		return nil
	})
}

func (s *Store) VariantOffer(ctx context.Context, id string) (string, error) {
	var offer string
	err := s.reader.QueryRowContext(ctx, `SELECT CASE WHEN cta_applied=1 THEN resolved_offer_url ELSE '' END FROM variants WHERE id=?`, id).Scan(&offer)
	return offer, err
}
