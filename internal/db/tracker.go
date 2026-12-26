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
	Status string `json:"status"`
	Seq    int64  `json:"seq"`
	Slug   string `json:"slug"`
	Kind   string `json:"kind"`
	Click  string `json:"click_id"`
	Tx     string `json:"tx_id"`
	Cents  int64  `json:"amount_cents"`
	At     string `json:"occurred_at"`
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
				if e.Status == "" {
					e.Status = "approved"
				}
				if e.Tx != e.Click || e.Cents != 0 || e.Status != "approved" {
					return fmt.Errorf("invalid click")
				}
			case "conversion", "refund":
				if (e.Kind == "conversion" && e.Status != "pending" && e.Status != "approved" && e.Status != "paid") ||
					(e.Kind == "refund" && e.Status != "refund") {
					return fmt.Errorf("invalid tracker status")
				}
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
			if err := mirrorEvent(ctx, c, origin, e, at); err != nil {
				return err
			}
			seq = e.Seq
		}
		r, err := c.ExecContext(ctx, `UPDATE tracker_cursor SET seq=?1,
 incomplete=(?2 OR EXISTS(SELECT 1 FROM tracker_events WHERE origin=?4 AND status='unverified')),
 synced_at=CASE WHEN ?2 THEN synced_at ELSE ?3 END WHERE origin=?4 AND seq=?5`, seq, more, FormatTime(now), origin, after)
		if err != nil {
			return err
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return fmt.Errorf("tracker cursor changed")
		}
		return nil
	})
}

// A status change gets a new upstream position but keeps its business key.
// Replaying the pre-0022 mirror may present the exact same row and sequence.
func mirrorEvent(ctx context.Context, c *sql.Conn, origin string, e TrackerEvent, at time.Time) error {
	const upsert = `INSERT INTO tracker_events AS t
 (origin,seq,slug,kind,click_id,tx_id,amount_cents,occurred_at,status) VALUES(?,?,?,?,?,?,?,?,?)
 ON CONFLICT(origin,kind,tx_id) DO UPDATE SET
  seq=excluded.seq,status=excluded.status,occurred_at=excluded.occurred_at
 WHERE t.click_id=excluded.click_id AND t.slug=excluded.slug AND t.amount_cents=excluded.amount_cents
 AND ((t.seq=excluded.seq AND t.occurred_at=excluded.occurred_at
       AND (t.status=excluded.status OR t.status='unverified'))
   OR (t.seq<excluded.seq AND t.kind='conversion'
       AND NOT EXISTS(SELECT 1 FROM tracker_events r WHERE r.origin=t.origin AND r.tx_id=t.tx_id AND r.kind='refund')
       AND ((t.status IN ('unverified','pending') AND excluded.status IN ('approved','paid'))
         OR (t.status='approved' AND excluded.status='paid' AND t.occurred_at=excluded.occurred_at))))`
	res, err := c.ExecContext(ctx, upsert, origin, e.Seq, e.Slug, e.Kind, e.Click, e.Tx, e.Cents, FormatTime(at), e.Status)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("conflicting tracker event")
	}
	return nil
}

// VariantOffer returns the offer address a video was sold with (the client's one for a video made for a
// campaign, else the brand's current one) and the tagged link rendered into its CTA.
func (s *Store) VariantOffer(ctx context.Context, id string) (offer, resolved string, err error) {
	err = s.reader.QueryRowContext(ctx, `SELECT CASE WHEN v.campaign_id IS NULL THEN b.offer_url ELSE coalesce(c.offer_url,'') END,
 CASE WHEN v.cta_applied=1 THEN v.resolved_offer_url ELSE '' END
FROM variants v JOIN brands b ON b.id=v.brand_id LEFT JOIN channel_campaigns c ON c.id=v.campaign_id WHERE v.id=?`, id).Scan(&offer, &resolved)
	return offer, resolved, err
}
