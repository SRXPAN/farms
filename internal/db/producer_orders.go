package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type ProducerOrder struct {
	TrialArm     string   `json:"trial_arm,omitempty"`
	Topic        string   `json:"topic"`
	ID           string   `json:"id"`
	Revision     int64    `json:"revision"`
	GoalRevision int64    `json:"goal_revision"`
	Key          string   `json:"key"`
	State        string   `json:"state"`
	TopicID      string   `json:"topic_id"`
	Account      string   `json:"account"`
	Slot         string   `json:"slot"`
	Preset       string   `json:"preset"`
	Variant      string   `json:"variant"`
	QC           string   `json:"qc"`
	Publications []string `json:"publications"`
}

type ProducerApproval struct {
	Revision     int64    `json:"revision"`
	GoalRevision int64    `json:"goal_revision"`
	Keys         []string `json:"keys"`
}

func producerOrders(ctx context.Context, q goalReader, brand string) ([]ProducerOrder, error) {
	rows, err := q.QueryContext(ctx, `SELECT o.id,o.revision,o.goal_revision,o.row_key,o.state,o.topic_id,o.account_id,o.slot_at,o.preset,
 coalesce(o.variant_id,''),coalesce(v.qc_status,''),coalesce((SELECT json_group_array(p.id) FROM publications p WHERE p.variant_id=o.variant_id),'[]'),
 coalesce((SELECT query FROM topics WHERE id=o.topic_id AND brand_id=o.brand_id),o.topic_id),
 coalesce((SELECT arm FROM producer_arms WHERE order_id=o.id),'')
 FROM producer_orders o LEFT JOIN variants v ON v.id=o.variant_id WHERE o.brand_id=? ORDER BY o.created_at DESC,o.id`, brand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ProducerOrder{}
	for rows.Next() {
		var o ProducerOrder
		var pubs string
		if err = rows.Scan(&o.ID, &o.Revision, &o.GoalRevision, &o.Key, &o.State, &o.TopicID, &o.Account, &o.Slot, &o.Preset, &o.Variant, &o.QC, &pubs, &o.Topic, &o.TrialArm); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(pubs), &o.Publications); err != nil {
			return nil, err
		}
		list = append(list, o)
	}
	return list, rows.Err()
}

func findOrder(ctx context.Context, q goalReader, brand, id string) (ProducerOrder, error) {
	orders, err := producerOrders(ctx, q, brand)
	if err != nil {
		return ProducerOrder{}, err
	}
	for _, o := range orders {
		if o.ID == id {
			return o, nil
		}
	}
	return ProducerOrder{}, sql.ErrNoRows
}

func (s *Store) ApproveProducerRows(ctx context.Context, brand string, a ProducerApproval, now time.Time) ([]ProducerOrder, error) {
	if len(a.Keys) < 1 || len(a.Keys) > 100 || a.Revision < 1 {
		return nil, errors.New("Виберіть від 1 до 100 пропозицій.")
	}
	var result []ProducerOrder
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		view, err := readPlans(ctx, c, brand)
		if err != nil {
			return err
		}
		seen := map[string]bool{}
		receipts := map[string]ProducerOrder{}
		for _, o := range view.Orders {
			if o.Revision == a.Revision && o.GoalRevision == a.GoalRevision {
				receipts[o.Key] = o
			}
		}
		for _, key := range a.Keys {
			if seen[key] {
				continue
			}
			seen[key] = true
			if o, ok := receipts[key]; ok {
				result = append(result, o)
				continue
			}
			if view.Current == nil || view.Current.Revision != a.Revision || view.Current.GoalRevision != a.GoalRevision || a.GoalRevision != view.GoalRevision {
				return ErrPlanConflict
			}
			o := ProducerOrder{ID: "ord_" + shortHashHex(fmt.Sprintf("%s:%d:%s", brand, a.Revision, key), 32), Key: key, Revision: a.Revision, GoalRevision: a.GoalRevision, State: "queued"}
			if _, err = checkProducerOrder(ctx, c, brand, &o, now); err != nil {
				return err
			}
			_, err = c.ExecContext(ctx, `INSERT INTO producer_orders(id,brand_id,revision,goal_revision,row_key,topic_id,account_id,slot_at,preset,state,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,'queued',?)`, o.ID, brand, o.Revision, o.GoalRevision, key, o.TopicID, o.Account, o.Slot, o.Preset, FormatTime(now))
			if err != nil {
				return err
			}
			o.Publications = []string{}
			result = append(result, o)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) CancelProducerOrder(ctx context.Context, brand, id string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		o, err := findOrder(ctx, c, brand, id)
		if err != nil || o.State == "cancelled" {
			return err
		}
		switch o.State {
		case "queued", "failed":
			return orderCAS(ctx, c, brand, id, o.State, "cancelled", "")
		case "draft":
			return errors.New("Сценарій уже написано. Відхилити його можна у списку відео.")
		}
		return errors.New("Сценарій саме пишеться. Скасувати завдання можна після завершення.")
	})
}

func orderCAS(ctx context.Context, c *sql.Conn, brand, id, from, to, variant string) error {
	res, err := c.ExecContext(ctx, "UPDATE producer_orders SET state=?,variant_id=nullif(?,'') WHERE brand_id=? AND id=? AND state=?", to, variant, brand, id, from)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return ErrPlanConflict
	}
	return err
}

// BeginProducerOrder runs under the exclusive StageProduce lease. A writing
// receipt without a committed variant can be resumed after a process crash. A failed one, for example after the
// model did not answer, may be tried again while its plan is the current one: every check of a new order applies.
func (s *Store) BeginProducerOrder(ctx context.Context, brand, id string, now time.Time) (ProducerOrder, PlanRow, error) {
	var o ProducerOrder
	var r PlanRow
	var interrupted error
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var err error
		o, err = findOrder(ctx, c, brand, id)
		if err != nil || o.State == "draft" {
			return err
		}
		switch o.State {
		case "queued", "writing":
		case "failed":
			var current int64
			if err := c.QueryRowContext(ctx, "SELECT coalesce(max(revision),0) FROM producer_plans WHERE brand_id=?", brand).Scan(&current); err != nil {
				return err
			}
			if current != o.Revision {
				return ErrPlanConflict
			}
		default:
			return ErrPlanConflict
		}
		r, err = checkProducerOrder(ctx, c, brand, &o, now)
		if err != nil {
			if o.State == "writing" && errors.Is(err, ErrPlanConflict) {
				interrupted = err
				return orderCAS(ctx, c, brand, id, "writing", "failed", "")
			}
			return err
		}
		if o.TrialArm == "" && r.Rule != "" {
			goal, err := readGoal(ctx, c, brand, now)
			if err != nil {
				return err
			}
			active, err := applicableRule(ctx, c, brand, r.Rule, goal.Goal.Metric, r, now)
			if err != nil {
				return err
			}
			if active {
				o.TrialArm = "B"
			}
		}
		return orderCAS(ctx, c, brand, id, o.State, "writing", "")
	})
	if err == nil {
		err = interrupted
	}
	return o, r, err
}

func (s *Store) FailProducerOrder(ctx context.Context, brand, id string) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error { return orderCAS(ctx, c, brand, id, "writing", "failed", "") })
}

func bindProducerOrder(ctx context.Context, c *sql.Conn, t Topic, b Storyboard, v Variant, now time.Time) error {
	if b.ProducerOrder == "" {
		return nil
	}
	o, err := findOrder(ctx, c, t.BrandID, b.ProducerOrder)
	if err != nil {
		return err
	}
	if o.State != "writing" || o.TopicID != t.ID || !b.Hold || o.Preset != b.Preset || len(b.Route.Accounts) != 1 || b.Route.Accounts[0] != o.Account {
		return ErrPlanConflict
	}
	if _, err = checkProducerOrder(ctx, c, t.BrandID, &o, now); err != nil {
		return err
	}
	if err = checkProducerRights(ctx, c, t.BrandID, o, b.ShotIDs); err != nil {
		return err
	}
	return orderCAS(ctx, c, t.BrandID, o.ID, "writing", "draft", v.ID)
}
