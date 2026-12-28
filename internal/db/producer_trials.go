package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type TrialRequest struct {
	Hypothesis string   `json:"hypothesis"`
	Metric     string   `json:"metric"`
	Minimum    float64  `json:"minimum"`
	Hours      int      `json:"hours"`
	PerArm     int      `json:"per_arm"`
	Deadline   string   `json:"deadline"`
	Orders     []string `json:"orders"`
}

type TrialProtocol struct {
	TrialRequest
	GoalRevision int64  `json:"goal_revision"`
	Timezone     string `json:"timezone"`
	Variable     string `json:"variable"`
	Control      string `json:"control"`
	Treatment    string `json:"treatment"`
	Unit         string `json:"unit"`
	Direction    string `json:"direction"`
	Method       string `json:"method"`
	Stop         string `json:"stop"`
}

var ErrTrialConflict = errors.New("Завдання вже використане, розпочате або застаріле. Оновіть план і виберіть інші сюжети.")

func trialProtocol(req TrialRequest, v GoalView) (TrialProtocol, error) {
	req.Hypothesis = strings.TrimSpace(req.Hypothesis)
	p := TrialProtocol{TrialRequest: req, GoalRevision: v.Revision, Timezone: v.Goal.Timezone,
		Variable: "hook_text", Control: "statement", Treatment: "question", Unit: "story", Direction: "increase",
		Method: "paired_mean_B_minus_A", Stop: "fixed_deadline_no_early_winner"}
	if p.Hypothesis == "" || utf8.RuneCountInString(p.Hypothesis) > 500 || p.Minimum <= 0 || math.IsNaN(p.Minimum) || math.IsInf(p.Minimum, 0) {
		return p, errors.New("Вкажіть гіпотезу й мінімальний корисний приріст понад нуль.")
	}
	if p.Metric != v.Goal.Metric || !slices.Contains([]string{"views", "subscribers", "retention"}, p.Metric) || p.Metric == "retention" && p.Minimum > 100 {
		return p, errors.New("Виберіть чинну метрику мети. Для утримання вкажіть до 100 відсоткових пунктів.")
	}
	if p.Hours != 24 && p.Hours != 72 && p.Hours != 168 {
		return p, errors.New("Доступні виміри за 24, 72 або 168 годин.")
	}
	if p.PerArm < 1 || p.PerArm > 3500 || len(p.Orders) != 2*p.PerArm {
		return p, errors.New("Виберіть рівно два різні сюжети на кожну пару A/B.")
	}
	return p, nil
}

type trialSlot struct {
	id, day, genre, channel, preset, rubric string
}

func (s trialSlot) block() string {
	return strings.Join([]string{s.channel, s.genre, s.preset, s.rubric}, "\x00")
}

// Pair nearest calendar days within the same channel, genre, rubric and
// duration. One independent coin per pair, even when the input is ordered.
func pairSlots(slots []trialSlot) ([][2]trialSlot, error) {
	slices.SortFunc(slots, func(a, b trialSlot) int {
		if n := strings.Compare(a.block(), b.block()); n != 0 {
			return n
		}
		if n := strings.Compare(a.day, b.day); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	var pairs [][2]trialSlot
	for i := 0; i < len(slots); i += 2 {
		a, b := slots[i], slots[i+1]
		if a.block() != b.block() {
			return nil, errors.New("Для кожної комбінації каналу, жанру, рубрики й тривалості потрібна парна кількість сюжетів.")
		}
		pairs = append(pairs, [2]trialSlot{a, b})
	}
	return pairs, nil
}

func trialSlots(ctx context.Context, c *sql.Conn, brand string, p TrialProtocol, v GoalView, now time.Time) ([]trialSlot, error) {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return nil, err
	}
	end, err := time.ParseInLocation(time.DateOnly, p.Deadline, loc)
	if err != nil || !end.AddDate(0, 0, 1).After(now) {
		return nil, errors.New("Перевірте дату завершення.")
	}
	var tolerance int
	if err = c.QueryRowContext(ctx, "SELECT tolerance FROM metric_ages WHERE hours=?", p.Hours).Scan(&tolerance); err != nil {
		return nil, err
	}
	orders, err := producerOrders(ctx, c, brand)
	if err != nil {
		return nil, err
	}
	index := map[string]ProducerOrder{}
	for _, o := range orders {
		index[o.ID] = o
	}
	var slots []trialSlot
	seen := map[string]bool{}
	var first, last time.Time
	for _, id := range p.Orders {
		o, ok := index[id]
		if !ok || o.State != "queued" || o.GoalRevision != p.GoalRevision {
			return nil, ErrTrialConflict
		}
		delete(index, id)
		var taken bool
		var genre string
		if err = c.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM producer_arms WHERE order_id=?),coalesce((SELECT genre FROM topic_editorial WHERE topic_id=?),'')`, id, o.TopicID).Scan(&taken, &genre); err != nil {
			return nil, err
		}
		if taken {
			return nil, ErrTrialConflict
		}
		r, err := checkProducerOrder(ctx, c, brand, &o, now)
		if err != nil {
			return nil, err
		}
		day, err := time.ParseInLocation(time.DateOnly, r.Day, loc)
		if err != nil {
			return nil, err
		}
		if first.IsZero() || day.Before(first) {
			first = day
		}
		if last.IsZero() || day.After(last) {
			last = day
		}
		if day.AddDate(0, 0, 1).Add(time.Duration(p.Hours)*time.Hour + time.Duration(tolerance)*time.Second).After(end.AddDate(0, 0, 1)) {
			return nil, fmt.Errorf("Для слота %s не вистачає часу на вимір за %d год. Продовжте термін.", r.Day, p.Hours)
		}
		if seen[planText(r.Topic)] || seen[planText(r.Angle)] {
			return nil, errors.New("У тесті потрібні різні сюжети та ракурси.")
		}
		seen[planText(r.Topic)], seen[planText(r.Angle)] = true, true
		slots = append(slots, trialSlot{id, r.Day, genre, r.Account, o.Preset, planText(r.Rubric)})
	}
	// A rolling cap also counts assignments made from earlier plan revisions.
	days := min(7, v.Goal.Days)
	if !last.Before(first.AddDate(0, 0, days)) {
		return nil, errors.New("Сюжети мають належати одному горизонту планування.")
	}
	quota := v.Daily * days * v.Goal.ExperimentPct / 100
	for start := first.AddDate(0, 0, 1-days); !start.After(last); start = start.AddDate(0, 0, 1) {
		from, to := start.Format(time.DateOnly), start.AddDate(0, 0, days).Format(time.DateOnly)
		needed := 0
		for _, s := range slots {
			if s.day >= from && s.day < to {
				needed++
			}
		}
		if needed == 0 {
			continue
		}
		var used int
		if err = c.QueryRowContext(ctx, `SELECT count(*) FROM producer_arms a JOIN producer_orders o ON o.id=a.order_id
 WHERE o.brand_id=? AND o.slot_at>=? AND o.slot_at<?`, brand, FormatTime(start), FormatTime(start.AddDate(0, 0, days))).Scan(&used); err != nil {
			return nil, err
		}
		if used+needed > quota {
			return nil, fmt.Errorf("Для експериментів доступно %d місць із %d, потрібно %d. Перевірте частку експериментів у меті.", max(0, quota-used), quota, needed)
		}
	}
	return slots, nil
}

func (s *Store) CreateProducerTrial(ctx context.Context, brand string, req TrialRequest, now time.Time) (string, error) {
	req.Orders = slices.Clone(req.Orders)
	slices.Sort(req.Orders)
	var id string
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		v, err := readGoal(ctx, c, brand, now)
		if err != nil {
			return err
		}
		p, err := trialProtocol(req, v)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		id = "trial_" + shortHashHex(brand+":"+string(raw), 32)
		var exists bool
		if err = c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM producer_trials WHERE id=? AND brand_id=?)", id, brand).Scan(&exists); err != nil || exists {
			return err
		}
		if v.Daily == 0 {
			return ErrPlanConflict
		}
		slots, err := trialSlots(ctx, c, brand, p, v, now)
		if err != nil {
			return err
		}
		pairs, err := pairSlots(slots)
		if err != nil {
			return err
		}
		if _, err = c.ExecContext(ctx, "INSERT INTO producer_trials(id,brand_id,protocol,created_at) VALUES(?,?,?,?)", id, brand, string(raw), FormatTime(now)); err != nil {
			return err
		}
		coins := make([]byte, len(pairs))
		if _, err = rand.Read(coins); err != nil {
			return err
		}
		for i, pair := range pairs {
			if coins[i]&1 != 0 {
				pair[0], pair[1] = pair[1], pair[0]
			}
			for j, slot := range pair {
				if _, err = c.ExecContext(ctx, "INSERT INTO producer_arms(order_id,trial_id,pair_no,arm,genre,day) VALUES(?,?,?,?,?,?)", slot.id, id, i+1, []string{"A", "B"}[j], slot.genre, slot.day); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return id, nil
}
