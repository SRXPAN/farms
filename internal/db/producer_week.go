package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type ProducerWeek struct {
	Start, End, Timezone, Metric                                                                          string
	Planned, Accepted, Cancelled, Failed, Posted, Delivered, Measured, Unknown, Interventions, Duplicates int
	Minutes                                                                                               *int
	Mean                                                                                                  *float64
	CostMicro                                                                                             int64
	Suggestion                                                                                            string
}
type PilotView struct {
	Revision    int
	Mode, Since string
	Baseline    *ProducerWeek
	Week        ProducerWeek
	Previous    ProducerWeek
}
type PilotChange struct {
	Revision     int    `json:"revision"`
	Mode         string `json:"mode"`
	Minutes      *int   `json:"minutes"`
	ClearMinutes bool   `json:"clear_minutes,omitempty"`
}

func pilotMode(ctx context.Context, q goalReader, brand string, at time.Time) (PilotView, error) {
	v := PilotView{Mode: "manual"}
	var raw string
	err := q.QueryRowContext(ctx, "SELECT revision,mode,started_at,baseline FROM producer_pilot WHERE brand_id=? AND started_at<=? ORDER BY revision DESC LIMIT 1", brand, FormatTime(at)).Scan(&v.Revision, &v.Mode, &v.Since, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return v, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &v.Baseline)
	}
	return v, err
}

func producerEnabled(ctx context.Context, q goalReader, brand string, at time.Time) error {
	v, err := pilotMode(ctx, q, brand, at)
	if err != nil {
		return err
	}
	if v.Mode != "manual" {
		return errors.New("Запуски продюсера вимкнено. Перевірте режим у тижневому звіті.")
	}
	return nil
}

// Seven complete local days ending at midnight after the selected Sunday.
// Use only the goal version that already existed at the cutoff.
func weekAt(ctx context.Context, q goalReader, brand string, at time.Time, calendar ...string) (ProducerWeek, time.Time, error) {
	var w ProducerWeek
	var zone, raw string
	if err := q.QueryRowContext(ctx, `SELECT target_timezone,coalesce((SELECT rules FROM producer_goals WHERE brand_id=?1 AND saved_at<=?2 ORDER BY revision DESC LIMIT 1),'{}') FROM brands WHERE id=?1`, brand, FormatTime(at)).Scan(&zone, &raw); err != nil {
		return w, at, err
	}
	g := ProducerGoal{Timezone: zone, Metric: "views"}
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		return w, at, err
	}
	if len(calendar) > 0 {
		g.Timezone = calendar[0]
	}
	loc, err := time.LoadLocation(g.Timezone)
	if err != nil {
		return w, at, err
	}
	local := at.In(loc)
	end := time.Date(local.Year(), local.Month(), local.Day()-((int(local.Weekday())+6)%7), 0, 0, 0, 0, loc)
	start := end.AddDate(0, 0, -7)
	lo, hi := FormatTime(start), FormatTime(end)
	w.Start, w.End, w.Timezone, w.Metric = start.Format(time.DateOnly), end.AddDate(0, 0, -1).Format(time.DateOnly), g.Timezone, g.Metric
	// Only proposals in the last revision of a day or actually ordered count.
	rows, err := q.QueryContext(ctx, `SELECT draft FROM producer_plans WHERE brand_id=? AND json_extract(draft,'$.at')<? ORDER BY revision`, brand, hi)
	if err != nil {
		return w, start, err
	}
	planned := map[string]map[string]bool{}
	for rows.Next() {
		var draft string
		var p ProducerPlan
		if err = rows.Scan(&draft); err != nil {
			rows.Close()
			return w, start, err
		}
		if err = json.Unmarshal([]byte(draft), &p); err != nil {
			rows.Close()
			return w, start, err
		}
		if p.At >= lo && p.Change.Action != "generate" {
			w.Interventions++
		}
		for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
			day := d.Format(time.DateOnly)
			if day >= p.Start && day <= p.End {
				planned[day] = map[string]bool{}
			}
		}
		for _, r := range p.Rows {
			if r.TopicID != "" && planned[r.Day] != nil {
				planned[r.Day][r.Key] = true
			}
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return w, start, err
	}
	rows, err = q.QueryContext(ctx, `SELECT o.row_key,o.slot_at,
 EXISTS(SELECT 1 FROM producer_events e WHERE e.order_id=o.id AND e.state='cancelled' AND e.at<?3),
 EXISTS(SELECT 1 FROM producer_events e WHERE e.order_id=o.id AND e.state='failed' AND e.at<?3)
  AND NOT EXISTS(SELECT 1 FROM producer_events d WHERE d.order_id=o.id AND d.state='draft' AND d.at<?3),
 (SELECT count(*) FROM publications p WHERE p.variant_id=o.variant_id AND p.account_id=o.account_id AND p.published_at>=?2 AND p.published_at<?3 AND p.status='PUBLISHED' AND p.studio_visibility='public')
 FROM producer_orders o WHERE o.brand_id=?1 AND o.created_at<?3 AND o.slot_at>=?2 AND o.slot_at<?3`, brand, lo, hi)
	if err != nil {
		return w, start, err
	}
	for rows.Next() {
		var key, slot string
		var cancelled, failed bool
		var delivered int
		if err = rows.Scan(&key, &slot, &cancelled, &failed, &delivered); err != nil {
			rows.Close()
			return w, start, err
		}
		ts, _ := ParseTime(slot)
		day := ts.In(loc).Format(time.DateOnly)
		if cancelled {
			w.Cancelled++
			continue
		}
		if planned[day] == nil {
			planned[day] = map[string]bool{}
		}
		planned[day][key] = true
		w.Accepted++
		if failed {
			w.Failed++
		}
		if delivered > 0 {
			w.Delivered++
			w.Duplicates += delivered - 1
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return w, start, err
	}
	for _, keys := range planned {
		w.Planned += len(keys)
	}
	err = q.QueryRowContext(ctx, historicalSamples+` SELECT count(*),count(value),avg(value) FROM (
 SELECT CASE ?5 WHEN 'retention' THEN m.retention_bp/100.0 WHEN 'subscribers' THEN m.subscribers_delta WHEN 'views' THEN m.views END value
 FROM eligible e LEFT JOIN samples c ON c.publication_id=e.id AND c.hours=24 AND unixepoch(e.published_at)+86400+(SELECT tolerance FROM metric_ages WHERE hours=24)<=unixepoch(?3)
 LEFT JOIN publication_metrics m ON m.id=c.metric_id WHERE e.published_at>=?4 AND e.published_at<?6)`, brand, "", FormatTime(at), lo, w.Metric, hi).Scan(&w.Posted, &w.Measured, &w.Mean)
	if err != nil {
		return w, start, err
	}
	err = q.QueryRowContext(ctx, `SELECT coalesce(sum(u.amount_micro),0),coalesce(sum(u.amount_micro IS NULL),0) FROM usage_share u JOIN llm_usage l ON l.id=u.usage_id JOIN platform_accounts a ON a.id=u.account_id WHERE a.brand_id=? AND l.at>=? AND l.at<?`, brand, lo, hi).Scan(&w.CostMicro, &w.Unknown)
	if err != nil {
		return w, start, err
	}
	// Read from append-only history so as-of queries preserve earlier values and explicit clears (NULL).
	err = q.QueryRowContext(ctx, `SELECT minutes FROM producer_time_history WHERE brand_id=? AND week=? AND recorded_at<=? ORDER BY recorded_at DESC, id DESC LIMIT 1`,
		brand, w.Start, FormatTime(at)).Scan(&w.Minutes)
	if errors.Is(err, sql.ErrNoRows) {
		err = q.QueryRowContext(ctx, "SELECT (SELECT minutes FROM producer_time WHERE brand_id=? AND week=? AND recorded_at<=?)",
			brand, w.Start, FormatTime(at)).Scan(&w.Minutes)
	}
	switch {
	case w.Duplicates > 0:
		w.Suggestion = "Призупиніть запуск і звірте повторні публікації."
	case w.Accepted > w.Delivered:
		w.Suggestion = "Перевірте чергу, пропущені слоти й контроль якості."
	case w.Posted == 0:
		w.Suggestion = "Зберіть базовий тиждень на одному каналі."
	case w.Measured < w.Posted:
		w.Suggestion = "Дочекайтеся зрілих вимірів або перевірте збори метрик."
	default:
		w.Suggestion = "Перегляньте результати експериментів. Середнє бренду не доводить причинного ефекту."
	}
	return w, start, err
}

func (s *Store) ProducerPilot(ctx context.Context, brand string, at time.Time) (PilotView, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return PilotView{}, err
	}
	defer tx.Rollback()
	v, err := pilotMode(ctx, tx, brand, at)
	if err != nil {
		return v, err
	}
	var start time.Time
	v.Week, start, err = weekAt(ctx, tx, brand, at)
	if err != nil {
		return v, err
	}
	v.Previous, _, err = weekAt(ctx, tx, brand, start, v.Week.Timezone)
	return v, err
}

func (s *Store) ChangePilot(ctx context.Context, brand string, in PilotChange, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		v, err := pilotMode(ctx, c, brand, now)
		if err != nil {
			return err
		}
		if v.Revision != in.Revision {
			return ErrPlanConflict
		}
		if in.Mode == "off" {
			_, err = c.ExecContext(ctx, "INSERT INTO producer_pilot VALUES(?,?,?,?,'null')", brand, v.Revision+1, in.Mode, FormatTime(now))
			return err
		}
		w, _, err := weekAt(ctx, c, brand, now)
		if err != nil {
			return err
		}
		if in.ClearMinutes {
			nowText := FormatTime(now)
			if _, err = c.ExecContext(ctx, "DELETE FROM producer_time WHERE brand_id=? AND week=?", brand, w.Start); err != nil {
				return err
			}
			_, err = c.ExecContext(ctx, "INSERT INTO producer_time_history(brand_id,week,minutes,recorded_at) VALUES(?,?,NULL,?)", brand, w.Start, nowText)
			return err
		}
		if in.Minutes != nil {
			if *in.Minutes < 0 || *in.Minutes > 10080 {
				return errors.New("Вкажіть хвилини за тиждень.")
			}
			nowText := FormatTime(now)
			if _, err = c.ExecContext(ctx, "INSERT INTO producer_time VALUES(?,?,?,?) ON CONFLICT(brand_id,week) DO UPDATE SET minutes=excluded.minutes,recorded_at=excluded.recorded_at", brand, w.Start, *in.Minutes, nowText); err != nil {
				return err
			}
			_, err = c.ExecContext(ctx, "INSERT INTO producer_time_history(brand_id,week,minutes,recorded_at) VALUES(?,?,?,?)", brand, w.Start, *in.Minutes, nowText)
			return err
		}
		if in.Mode != "manual" && in.Mode != "observe" {
			return errors.New("Перевірте режим.")
		}
		if in.Mode == "observe" {
			var other bool
			err = c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM producer_pilot p WHERE brand_id!=? AND mode='observe' AND revision=(SELECT max(revision) FROM producer_pilot x WHERE x.brand_id=p.brand_id))`, brand).Scan(&other)
			if err != nil {
				return err
			}
			if other {
				return errors.New("Завершіть спостереження за іншим брендом.")
			}
		}
		if v.Baseline != nil {
			w = *v.Baseline
		}
		raw, err := json.Marshal(w)
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "INSERT INTO producer_pilot VALUES(?,?,?,?,?)", brand, v.Revision+1, in.Mode, FormatTime(now), string(raw))
		return err
	})
}
