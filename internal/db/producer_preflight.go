package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"farms/internal/monetize"
	"farms/internal/rights"
)

func checkProducerOrder(ctx context.Context, c *sql.Conn, brand string, o *ProducerOrder, now time.Time) (PlanRow, error) {
	var r PlanRow
	if err := producerEnabled(ctx, c, brand, now); err != nil {
		return r, err
	}
	var raw string
	if err := c.QueryRowContext(ctx, "SELECT draft FROM producer_plans WHERE brand_id=? AND revision=?", brand, o.Revision).Scan(&raw); err != nil {
		return r, err
	}
	var p ProducerPlan
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return r, err
	}
	for _, row := range p.Rows {
		if row.Key == o.Key {
			r = row
			break
		}
	}
	v, err := readGoal(ctx, c, brand, now)
	if err != nil {
		return r, err
	}
	// AP4 only permits a held local text order, with no paid fallback or rendering.
	zero := int64(0)
	if r.TopicID == "" || p.GoalRevision != o.GoalRevision || v.Revision != o.GoalRevision || !v.AllowsSpend(0, &zero) || !slices.Contains(v.Goal.Channels, r.Account) {
		return r, ErrPlanConflict
	}
	loc, err := time.LoadLocation(v.Goal.Timezone)
	if err != nil {
		return r, err
	}
	// A queued script can still be written on its target day, but never after it.
	today := now.In(loc)
	if r.Day < today.Format(time.DateOnly) || r.Day > p.End || p.Timezone != v.Goal.Timezone {
		return r, ErrPlanConflict
	}
	start, err := time.ParseInLocation(time.DateOnly, p.Start, loc)
	if err != nil {
		return r, err
	}
	days, err := planDays(start.AddDate(0, 0, -1), v.Goal)
	if err != nil {
		return r, err
	}
	day, err := time.ParseInLocation(time.DateOnly, r.Day, loc)
	if err != nil {
		return r, err
	}
	limit := 0
	for _, ch := range v.Channels {
		if ch.ID == r.Account && ch.Handle+" · "+ch.Platform == r.Channel {
			limit = ch.Limit
		}
	}
	if limit <= 0 {
		return r, ErrPlanConflict
	}
	var seconds int
	if err = c.QueryRowContext(ctx, "SELECT coalesce(lock_format_sec,format_sec,40) FROM platform_accounts WHERE id=? AND brand_id=?", r.Account, brand).Scan(&seconds); err != nil {
		return r, err
	}
	if o.TopicID != "" && (o.TopicID != r.TopicID || o.Account != r.Account || o.Preset != GeoPreset(seconds)) {
		return r, ErrPlanConflict
	}
	o.Topic = r.Topic
	if o.TrialArm != "" {
		var same bool
		if err = c.QueryRowContext(ctx, "SELECT genre=coalesce((SELECT genre FROM topic_editorial WHERE topic_id=?),'') FROM producer_arms WHERE order_id=?", r.TopicID, o.ID).Scan(&same); err != nil {
			return r, err
		}
		if !same {
			return r, ErrTrialConflict
		}
	}
	o.Account, o.TopicID, o.Preset, o.Slot = r.Account, r.TopicID, GeoPreset(seconds), FormatTime(day)
	busy := map[string]bool{}
	remaining := v.Goal.Daily
	for i := 0; i < min(7, v.Goal.Days); i++ {
		rows, err := c.QueryContext(ctx, planOccupancy, brand, FormatTime(days[i]), FormatTime(days[i+1]), o.ID)
		if err != nil {
			return r, err
		}
		for rows.Next() {
			var id, src string
			var n int
			if err = rows.Scan(&id, &src, &n); err != nil {
				rows.Close()
				return r, err
			}
			if src == TopicSourceID(r.TopicID) && n > 0 {
				busy[r.TopicID] = true
			}
			if days[i].Equal(day) && slices.Contains(v.Goal.Channels, id) {
				remaining -= n
				if id == r.Account {
					limit -= n
				}
			}
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return r, err
		}
	}
	if remaining <= 0 || limit <= 0 {
		return r, ErrPlanConflict
	}
	var duplicate bool
	if err = c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM producer_orders WHERE brand_id=? AND topic_id=? AND id!=? AND state IN ('queued','writing'))`, brand, r.TopicID, o.ID).Scan(&duplicate); err != nil {
		return r, err
	}
	if duplicate {
		return r, ErrPlanConflict
	}
	options, _, err := candidates(ctx, c, brand, v.Goal, busy)
	if err != nil {
		return r, err
	}
	for _, a := range options {
		if a.TopicID == r.TopicID && a.Topic == r.Topic && a.Angle == r.Angle && a.Series == r.Series && a.Rubric == r.Rubric {
			return r, checkProducerRights(ctx, c, brand, *o, nil)
		}
	}
	return r, ErrPlanConflict
}

// Check the same grant keys and platform coverage as the release guard. At
// storyboard commit also check every actual shot before recording the link.
func checkProducerRights(ctx context.Context, c *sql.Conn, brand string, o ProducerOrder, selected []string) error {
	var platform string
	if err := c.QueryRowContext(ctx, "SELECT platform FROM platform_accounts WHERE id=? AND brand_id=?", o.Account, brand).Scan(&platform); err != nil {
		return err
	}
	var minimum int
	if err := c.QueryRowContext(ctx, "SELECT min_clean_shots FROM topics WHERE id=? AND brand_id=?", o.TopicID, brand).Scan(&minimum); err != nil {
		return err
	}
	minimum = max(minimum, monetize.PresetFor(o.Preset).MinShots)
	rows, err := c.QueryContext(ctx, shotSelect+" WHERE topic_id=? AND id IN (SELECT id FROM editorial_pool WHERE topic_id=? AND uses<3)", o.TopicID, o.TopicID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var pool []TopicShot
	for rows.Next() {
		sh, err := scanShot(rows)
		if err != nil {
			return err
		}
		pool = append(pool, sh)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	allowed := map[string]bool{}
	for _, sh := range pool {
		var g rights.Grant
		var platforms string
		var grant *rights.Grant
		err = c.QueryRowContext(ctx, "SELECT kind,proof,platforms,attribution FROM footage_rights WHERE brand_id=? AND rights_key=?", brand, sh.RightsKey()).Scan(&g.Kind, &g.Proof, &platforms, &g.Attribution)
		if err == nil {
			if err = json.Unmarshal([]byte(platforms), &g.Platforms); err != nil {
				return err
			}
			grant = &g
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		permit := rights.Decide(sh.License, sh.SourceURL, grant)
		if permit.Allowed && permit.Covers(platform) == "" {
			allowed[sh.ID] = true
		}
	}
	if len(allowed) < minimum {
		return fmt.Errorf("Для %s дозволено %d кадрів із потрібних %d. Перевірте права й матеріали.", platform, len(allowed), minimum)
	}
	for _, id := range selected {
		if !allowed[id] {
			return errors.New("Дозвіл на вибраний кадр відсутній або змінився.")
		}
	}
	return nil
}
