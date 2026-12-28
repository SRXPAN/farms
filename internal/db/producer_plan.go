package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrPlanConflict = errors.New("Умови або версія змінилися. Відкрийте план знову й перерахуйте його.")

type PlanRow struct {
	Rule    string `json:"rule,omitempty"`
	Key     string `json:"key"`
	Day     string `json:"day"`
	Account string `json:"account"`
	Channel string `json:"channel"`
	Pinned  bool   `json:"pinned"`
	Gap     string `json:"gap,omitempty"`
	proposal
}

type ProducerPlan struct {
	Revision     int64             `json:"revision"`
	GoalRevision int64             `json:"goal_revision"`
	At           string            `json:"at"`
	Start        string            `json:"start"`
	End          string            `json:"end"`
	Timezone     string            `json:"timezone"`
	Metric       string            `json:"metric"`
	Blocked      string            `json:"blocked,omitempty"`
	Rows         []PlanRow         `json:"rows"`
	Rejected     map[string]string `json:"rejected"`
	Change       PlanChange        `json:"change"`
}

type PlanChange struct {
	Revision     int64  `json:"revision"`
	GoalRevision int64  `json:"goal_revision"`
	Action       string `json:"action"`
	Key          string `json:"key,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

type PlanView struct {
	Orders       []ProducerOrder `json:"orders"`
	GoalRevision int64           `json:"goal_revision"`
	Current      *ProducerPlan   `json:"current"`
	Previous     *ProducerPlan   `json:"previous"`
}

func readPlans(ctx context.Context, q goalReader, brand string) (PlanView, error) {
	var v PlanView
	err := q.QueryRowContext(ctx, "SELECT coalesce((SELECT max(revision) FROM producer_goals WHERE brand_id=?1),0) FROM brands WHERE id=?1", brand).Scan(&v.GoalRevision)
	if err != nil {
		return v, err
	}
	rows, err := q.QueryContext(ctx, "SELECT draft FROM producer_plans WHERE brand_id=? ORDER BY revision DESC LIMIT 2", brand)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		var p ProducerPlan
		if err = rows.Scan(&raw); err != nil {
			return v, err
		}
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return v, err
		}
		if v.Current == nil {
			v.Current = &p
		} else {
			v.Previous = &p
		}
	}
	if err = rows.Err(); err == nil {
		v.Orders, err = producerOrders(ctx, q, brand)
	}
	return v, err
}

func (s *Store) ProducerPlans(ctx context.Context, brand string) (PlanView, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return PlanView{}, err
	}
	defer tx.Rollback()
	return readPlans(ctx, tx, brand)
}

func (s *Store) ChangeProducerPlan(ctx context.Context, brand string, c PlanChange, now time.Time) (PlanView, error) {
	var out PlanView
	c.Reason = strings.TrimSpace(c.Reason)
	if utf8.RuneCountInString(c.Reason) > 300 || ((c.Action == "reject" || c.Action == "replace") && c.Reason == "") {
		return out, errors.New("Вкажіть причину до 300 символів.")
	}
	err := s.WithWriteTx(ctx, func(q *sql.Conn) error {
		pilot, err := pilotMode(ctx, q, brand, now)
		if err != nil {
			return err
		}
		if pilot.Mode == "off" {
			return errors.New("Продюсера вимкнено в тижневому звіті.")
		}
		v, err := readPlans(ctx, q, brand)
		if err != nil {
			return err
		}
		var old ProducerPlan
		if v.Current != nil {
			old = *v.Current
		}
		if old.Revision != c.Revision || c.GoalRevision != v.GoalRevision {
			return ErrPlanConflict
		}
		for _, o := range v.Orders {
			if o.Revision != old.Revision || o.State == "cancelled" || o.State == "failed" {
				continue
			}
			if c.Action != "generate" {
				return errors.New("Спочатку перерахуйте решту плану після схвалення.")
			}
			for i, r := range old.Rows {
				if r.Key == o.Key {
					old.Rows[i].Pinned = false
				}
			}
		}
		p, err := buildDraft(ctx, q, brand, old, c, now)
		if err != nil {
			return err
		}
		p.Revision = old.Revision + 1
		p.Change = c
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		if _, err = q.ExecContext(ctx, "INSERT INTO producer_plans(brand_id,revision,draft) VALUES(?,?,?)", brand, p.Revision, string(raw)); err != nil {
			return err
		}
		out, err = readPlans(ctx, q, brand)
		return err
	})
	return out, err
}

func buildDraft(ctx context.Context, q goalReader, brand string, old ProducerPlan, c PlanChange, now time.Time) (ProducerPlan, error) {
	var p ProducerPlan
	var target *PlanRow
	for i := range old.Rows {
		if old.Rows[i].Key == c.Key {
			target = &old.Rows[i]
		}
	}
	if c.Action != "generate" {
		if target == nil || target.TopicID == "" {
			return p, errors.New("Оберіть пропозицію.")
		}
		if c.Action == "unpin" && target.Pinned {
			target.Pinned = false
			return old, nil
		}
		if target.Pinned {
			return p, errors.New("Спершу відкріпіть пропозицію.")
		}
		if c.Action != "pin" && c.Action != "replace" && c.Action != "reject" {
			return p, errors.New("Невідома дія.")
		}
		if old.GoalRevision != c.GoalRevision {
			return p, ErrPlanConflict
		}
	}
	v, err := readGoal(ctx, q, brand, now)
	if err != nil {
		return p, err
	}
	if v.Goal.Timezone == "" && v.Revision == 0 {
		v.Goal.Timezone = "UTC"
	}
	days, err := planDays(now, v.Goal)
	if err != nil {
		return p, err
	}
	p = ProducerPlan{
		GoalRevision: v.Revision, At: FormatTime(now), Timezone: v.Goal.Timezone, Metric: v.Goal.Metric,
		Start: days[0].Format(time.DateOnly), End: days[min(7, v.Goal.Days)-1].Format(time.DateOnly),
		Rejected: map[string]string{}, Blocked: v.Blocked,
	}
	if !v.Goal.Enabled {
		p.Blocked = "Увімкніть мету продюсера й виберіть канали в налаштуваннях."
	}
	pins := map[string]PlanRow{}
	if old.Start == p.Start && old.Timezone == p.Timezone {
		p.Rejected = old.Rejected
	}
	if c.Action != "generate" && (old.Start != p.Start || old.Timezone != p.Timezone) {
		return p, ErrPlanConflict
	}
	for _, r := range old.Rows {
		if r.Pinned && r.Day >= p.Start {
			pins[r.Key] = r
		}
	}
	rows, busy, err := availableRows(ctx, q, brand, v, days, pins)
	if err != nil {
		return p, err
	}
	p.Rows = rows
	if len(rows) == 0 && len(pins) == 0 && c.Action == "generate" {
		if p.Blocked == "" {
			p.Blocked = "Усі місця вже зайняті або зарезервовані."
		}
		return p, nil
	}
	choices, missing, err := candidates(ctx, q, brand, v.Goal, busy)
	if err != nil {
		return p, err
	}
	valid := map[string]proposal{}
	for _, a := range choices {
		valid[a.TopicID] = a
	}
	seen := map[string]bool{}
	mark := func(a proposal) { seen[planText(a.Topic)] = true; seen[planText(a.Angle)] = true }
	if c.Action != "generate" {
		if len(rows) != len(old.Rows) {
			return p, ErrPlanConflict
		}
		for _, r := range old.Rows {
			pins[r.Key] = r
		}
	}
	for i, r := range rows {
		if keep, ok := pins[r.Key]; ok {
			a, exists := valid[keep.TopicID]
			if keep.TopicID != "" && (!exists || a.Angle != keep.Angle || a.Topic != keep.Topic ||
				a.Series != keep.Series || a.Rubric != keep.Rubric || r.Channel != keep.Channel ||
				old.Timezone != p.Timezone || old.Metric != p.Metric) {
				return p, errors.New("Тема або канал змінилися. Зніміть закріплення за потреби й перерахуйте план.")
			}
			rows[i] = keep
			delete(pins, r.Key)
			mark(keep.proposal)
		}
	}
	if len(pins) > 0 {
		return p, errors.New("Місце більше недоступне. Зніміть закріплення й перерахуйте план.")
	}
	if c.Action == "pin" {
		target.Pinned = true
		return old, nil
	}
	if c.Action != "generate" {
		p.Rejected[planText(target.Topic)] = c.Reason
	}
	review, err := readProducerReview(ctx, q, brand, "", p.Metric, 24, now)
	if err != nil {
		return p, err
	}
	for i := range rows {
		r := &rows[i]
		if c.Action != "generate" {
			if r.Key != c.Key {
				continue
			}
			r.proposal = proposal{}
			if c.Action == "reject" {
				r.Gap = "Відхилено · " + c.Reason
				continue
			}
		} else if r.Pinned {
			continue
		}
		best := -1
		for _, a := range choices {
			if seen[planText(a.Topic)] || seen[planText(a.Angle)] || p.Rejected[planText(a.Topic)] != "" {
				continue
			}
			for _, g := range review.Groups {
				if g.Account != r.Account || g.Genre == "" || planText(g.Genre) != planText(a.Rubric) {
					continue
				}
				w := g.Weeks[2]
				if w.N >= 3 && w.Missing == 0 && w.Median != nil {
					value := fmt.Sprintf("%g", *w.Median)
					if p.Metric == "retention" {
						value = fmt.Sprintf("%.2f %%", *w.Median/100)
					}
					a.Evidence = fmt.Sprintf("%s · медіана за 24 год %s · %d вимірів", g.Genre, value, w.N)
					if g.Decline || g.Repeated {
						a.Why += " · перевірити іншу подачу"
						a.Format = "Коротке пояснення з ведучим"
					} else {
						a.score++
					}
				}
			}
			if a.score > best {
				r.proposal = a
				best = a.score
			}
		}
		if r.TopicID == "" {
			if c.Action == "replace" {
				return p, errors.New("Немає іншої доступної теми. Додайте матеріал або відхиліть пропозицію.")
			}
			r.Gap = "Немає інших допустимих тем без повторів."
			if missing > 0 {
				r.Gap += fmt.Sprintf(" Без доступних кадрів — %d.", missing)
			}
		} else {
			mark(r.proposal)
		}
	}
	if c.Action == "generate" || c.Action == "replace" {
		if err = attachLearning(ctx, q, brand, &p, now); err != nil {
			return p, err
		}
	}
	return p, nil
}
