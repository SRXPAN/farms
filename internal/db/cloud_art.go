package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"farms/internal/cloudart"
)

const cloudOrderSelect = `SELECT id,brand_id,character,name,look,state,refs,outfits,uploads,consents,max_calls,max_micro,coalesce(until_at,''),
 price_draw,price_edit,coalesce(base_sha,''),neck,neck_x,neck_y,coalesce(edition,''),note,coalesce(closed_at,''),created_at FROM cloud_orders `

func when(s string) time.Time {
	t, _ := ParseTime(s)
	return t
}

func timeOrNull(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return FormatTime(t.UTC())
}

func scanCloudOrder(row interface{ Scan(...any) error }) (o cloudart.Order, err error) {
	var refs, outfits, uploads, consents, until, closed, created string
	err = row.Scan(&o.ID, &o.Brand, &o.Character, &o.Name, &o.Look, &o.State, &refs, &outfits, &uploads, &consents, &o.MaxCalls, &o.MaxMicro, &until,
		&o.PriceDraw, &o.PriceEdit, &o.Base, &o.Neck, &o.NeckX, &o.NeckY, &o.Edition, &o.Note, &closed, &created)
	if err != nil {
		return o, err
	}
	o.Until, o.ClosedAt, o.CreatedAt = when(until), when(closed), when(created)
	return o, errors.Join(json.Unmarshal([]byte(refs), &o.Refs), json.Unmarshal([]byte(outfits), &o.Outfits),
		json.Unmarshal([]byte(uploads), &o.Uploads), json.Unmarshal([]byte(consents), &o.Consents))
}

func (s *Store) cloudOrders(ctx context.Context, where string, args ...any) ([]cloudart.Order, error) {
	rows, err := s.reader.QueryContext(ctx, cloudOrderSelect+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []cloudart.Order{}
	for rows.Next() {
		o, err := scanCloudOrder(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

func (s *Store) CloudWork(ctx context.Context) ([]cloudart.Order, error) {
	return s.cloudOrders(ctx, "WHERE state IN ('TRIAL','BATCH','CHECK','STOP') ORDER BY created_at")
}

func (s *Store) CloudOrders(ctx context.Context, brand string) ([]cloudart.Order, error) {
	return s.cloudOrders(ctx, "WHERE brand_id=? ORDER BY created_at DESC", brand)
}

func (s *Store) CloudOrder(ctx context.Context, id string) (cloudart.Order, error) {
	return scanCloudOrder(s.reader.QueryRowContext(ctx, cloudOrderSelect+"WHERE id=?", id))
}

func (s *Store) CloudCalls(ctx context.Context, order string) ([]cloudart.Call, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id,order_id,part,attempt,state,spent,reserve_micro,prompt,seed,coalesce(provider_id,''),status_url,result_url,
 cancel_url,cancel_asked,sha256,fit,poses,reason,coalesce(sent_at,''),coalesce(ended_at,'') FROM cloud_calls WHERE order_id=? ORDER BY rowid`, order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []cloudart.Call{}
	for rows.Next() {
		var c cloudart.Call
		var poses, sent, ended string
		if err = rows.Scan(&c.ID, &c.Order, &c.Part, &c.Attempt, &c.State, &c.Spent, &c.Reserve, &c.Prompt, &c.Seed, &c.Provider, &c.StatusURL, &c.ResultURL,
			&c.CancelURL, &c.Asked, &c.SHA, &c.Fit, &poses, &c.Reason, &sent, &ended); err != nil {
			return nil, err
		}
		c.SentAt, c.EndedAt = when(sent), when(ended)
		_ = json.Unmarshal([]byte(poses), &c.Poses)
		list = append(list, c)
	}
	return list, rows.Err()
}

// one runs a change that has to touch exactly one row in the expected state.
func one(ctx context.Context, c *sql.Conn, query string, args ...any) error {
	res, err := c.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return cloudart.ErrChanged
	}
	return nil
}

// CloudClaim is the only door to a paid request: limits, time, parallel work and the reserve are one transaction.
func (s *Store) CloudClaim(ctx context.Context, call cloudart.Call, reserve int64, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var state, until string
		var calls, used, active int
		var most, micro int64
		err := c.QueryRowContext(ctx, `SELECT o.state,coalesce(o.until_at,''),o.max_calls,o.max_micro,
 (SELECT count(*) FROM cloud_calls WHERE order_id=o.id AND spent=1),(SELECT coalesce(sum(reserve_micro),0) FROM cloud_calls WHERE order_id=o.id AND spent=1),
 (SELECT count(*) FROM cloud_calls WHERE state IN ('SENDING','SENT','UNKNOWN')) FROM cloud_orders o WHERE o.id=?`, call.Order).
			Scan(&state, &until, &calls, &most, &used, &micro, &active)
		switch {
		case err != nil:
			return err
		case state != string(cloudart.Trial) && state != string(cloudart.Batch) || active >= cloudart.Parallel:
			return cloudart.ErrChanged
		case !when(until).After(now):
			return cloudart.ErrTime
		case used >= calls || micro+reserve > most || reserve <= 0:
			return cloudart.ErrLimit
		}
		return one(ctx, c, "UPDATE cloud_calls SET state='SENDING',spent=1,reserve_micro=?,sent_at=? WHERE id=? AND order_id=? AND state='PLANNED'",
			reserve, FormatTime(now.UTC()), call.ID, call.Order)
	})
}

func (s *Store) CloudCall(ctx context.Context, v cloudart.Call, from cloudart.CallState) error {
	var provider any
	if v.Provider != "" {
		provider = v.Provider
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, `UPDATE cloud_calls SET state=?,spent=?,reserve_micro=?,provider_id=?,status_url=?,result_url=?,cancel_url=?,cancel_asked=?,sha256=?,reason=?,
 sent_at=?,ended_at=? WHERE id=? AND state=?`, v.State, v.Spent, v.Reserve, provider, v.StatusURL, v.ResultURL, v.CancelURL, v.Asked, v.SHA, v.Reason,
			timeOrNull(v.SentAt), timeOrNull(v.EndedAt), v.ID, from)
	})
}

func planCalls(ctx context.Context, c *sql.Conn, calls []cloudart.Call) error {
	for _, v := range calls {
		if _, err := c.ExecContext(ctx, "INSERT INTO cloud_calls(id,order_id,part,attempt,prompt,seed) VALUES(?,?,?,?,?,?)",
			v.ID, v.Order, v.Part, v.Attempt, v.Prompt, v.Seed); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) CloudPlan(ctx context.Context, _ string, calls []cloudart.Call) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return planCalls(ctx, c, calls) })
}

func (s *Store) CloudMove(ctx context.Context, id string, from, to cloudart.State, note string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		// The proof that the provider works on nothing: every request of the order is over.
		return one(ctx, c, `UPDATE cloud_orders SET state=?,note=?,updated_at=?,closed_at=CASE WHEN NOT EXISTS
 (SELECT 1 FROM cloud_calls WHERE order_id=cloud_orders.id AND state IN ('PLANNED','SENDING','SENT','UNKNOWN')) THEN coalesce(closed_at,?) END WHERE id=? AND state=?`,
			to, note, FormatTime(now.UTC()), FormatTime(now.UTC()), id, from)
	})
}

func (s *Store) CloudGiven(ctx context.Context, id string, uploads map[string]cloudart.Upload) error {
	raw, _ := json.Marshal(uploads)
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, "UPDATE cloud_orders SET uploads=? WHERE id=?", string(raw), id)
	})
}

func (s *Store) CloudFits(ctx context.Context, id string, neck [2]int, fits []cloudart.Call, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for _, f := range fits {
			poses, _ := json.Marshal(append([]string{}, f.Poses...))
			if _, err := c.ExecContext(ctx, "UPDATE cloud_calls SET fit=?,reason=?,poses=? WHERE id=? AND order_id=?", f.Fit, f.Reason, string(poses), f.ID, id); err != nil {
				return err
			}
		}
		return one(ctx, c, "UPDATE cloud_orders SET neck_x=?,neck_y=?,updated_at=? WHERE id=? AND state='CHECK'", neck[0], neck[1], FormatTime(now.UTC()), id)
	})
}

// CloudLoseSending runs once after a start: a request that was being sent by a dead process may have been taken.
func (s *Store) CloudLoseSending(ctx context.Context) (int, error) {
	var n int64
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, "UPDATE cloud_calls SET state='UNKNOWN',reason='Програму закрито під час надсилання, звіряємо з fal.ai' WHERE state='SENDING'")
		if err == nil {
			n, _ = res.RowsAffected()
		}
		return err
	})
	return int(n), err
}

// CloudDraft creates an order or changes one that has not been agreed yet.
func (s *Store) CloudDraft(ctx context.Context, o cloudart.Order, now time.Time) error {
	refs, _ := json.Marshal(append([]string{}, o.Refs...))
	ts := FormatTime(now.UTC())
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return one(ctx, c, `INSERT INTO cloud_orders(id,brand_id,character,name,look,refs,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET name=excluded.name,look=excluded.look,refs=excluded.refs,updated_at=excluded.updated_at WHERE state='DRAFT'`,
			o.ID, o.Brand, o.Character, o.Name, o.Look, string(refs), ts, ts)
	})
}

// CloudAgree writes the consent of the owner together with the requests it allows. The new limit is what has been spent plus
// what was agreed now, so an old unused rest never adds up in silence.
func (s *Store) CloudAgree(ctx context.Context, o cloudart.Order, from cloudart.State, say cloudart.Consent, calls []cloudart.Call, now time.Time) error {
	to := cloudart.Batch
	if say.Stage == "trial" {
		to = cloudart.Trial
	}
	say.At = FormatTime(now.UTC())
	consents, _ := json.Marshal(append(append([]cloudart.Consent{}, o.Consents...), say))
	outfits, _ := json.Marshal(append([]string{}, o.Outfits...))
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if err := one(ctx, c, `UPDATE cloud_orders SET state=?,note='',consents=?,outfits=?,price_draw=?,price_edit=?,until_at=?,closed_at=NULL,updated_at=?,
 max_calls=?+(SELECT count(*) FROM cloud_calls WHERE order_id=cloud_orders.id AND spent=1),
 max_micro=?+(SELECT coalesce(sum(reserve_micro),0) FROM cloud_calls WHERE order_id=cloud_orders.id AND spent=1) WHERE id=? AND state=?`,
			to, string(consents), string(outfits), o.PriceDraw, o.PriceEdit, FormatTime(now.Add(time.Duration(say.Minutes)*time.Minute).UTC()), say.At,
			say.Calls, say.Micro, o.ID, from); err != nil {
			return err
		}
		return planCalls(ctx, c, calls)
	})
}
