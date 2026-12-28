package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"time"
)

type PairEvidence struct {
	Number      int      `json:"number"`
	Arm         string   `json:"arm"`
	Order       string   `json:"order"`
	Publication string   `json:"publication"`
	MetricID    *int64   `json:"metric_id"`
	Value       *float64 `json:"value"`
	Problem     string   `json:"problem,omitempty"`
	Account     string   `json:"account"`
	Genre       string   `json:"genre"`
	Preset      string   `json:"preset"`
}
type TrialEffect struct {
	Trial                           string         `json:"trial"`
	Protocol                        TrialProtocol  `json:"protocol"`
	At                              string         `json:"at"`
	Final                           bool           `json:"final"`
	Members                         []PairEvidence `json:"members"`
	Missing                         map[string]int `json:"missing"`
	Deviations                      int            `json:"deviations"`
	Pairs                           int            `json:"pairs"`
	MeanA, MeanB, Effect, Low, High *float64
	Reason                          string `json:"reason"`
	Recommend                       bool   `json:"recommend"`
}

// Conservative two-sided paired t interval. Use rounded-up critical values
// for the lower endpoint of each df band. No inference from incomplete pairs.
func pairedCritical(n int) float64 {
	switch {
	case n < 2:
		return 0
	case n <= 6:
		return []float64{0, 0, 12.707, 4.303, 3.183, 2.777, 2.571}[n]
	case n <= 10:
		return 2.447
	case n <= 20:
		return 2.229
	case n <= 30:
		return 2.086
	case n <= 60:
		return 2.043
	default:
		return 2.001
	}
}

func (e *TrialEffect) summarize() {
	e.Missing = map[string]int{"A": 0, "B": 0}
	valid := map[int]map[string]float64{}
	for _, m := range e.Members {
		if m.Problem != "" {
			e.Deviations++
		}
		if m.Value == nil {
			e.Missing[m.Arm]++
			continue
		}
		if valid[m.Number] == nil {
			valid[m.Number] = map[string]float64{}
		}
		valid[m.Number][m.Arm] = *m.Value
	}
	var sumA, sumB, mean, m2, maxDiff float64
	for i := 1; i <= e.Protocol.PerArm; i++ {
		p := valid[i]
		if len(p) != 2 {
			continue
		}
		a, b := p["A"], p["B"]
		e.Pairs++
		sumA += a
		sumB += b
		d := b - a
		maxDiff = math.Max(maxDiff, d)
		delta := d - mean
		mean += delta / float64(e.Pairs)
		m2 += delta * (d - mean)
	}
	n := float64(e.Pairs)
	if n > 0 {
		a, b := sumA/n, sumB/n
		e.MeanA = &a
		e.MeanB = &b
		e.Effect = &mean
	}
	if n >= 2 {
		margin := pairedCritical(e.Pairs) * math.Sqrt(math.Max(0, m2)/(n*(n-1)))
		low, high := mean-margin, mean+margin
		e.Low, e.High = &low, &high
	}
	switch {
	case !e.Final:
		e.Reason = "Проміжний зріз. Термін тесту ще не завершився."
	case e.Pairs != e.Protocol.PerArm || e.Deviations != 0 || len(e.Members) != 2*e.Protocol.PerArm:
		e.Reason = "Є втрати або відхилення. Зміна заблокована."
	case e.Pairs < 6:
		e.Reason = "Менше шести повних пар. Лише опис результатів."
	case *e.Low < e.Protocol.Minimum:
		e.Reason = "Інтервал не підтверджує мінімальний корисний приріст."
	case (n*mean-maxDiff)/(n-1) < e.Protocol.Minimum:
		e.Reason = "Результат залежить від однієї пари."
	default:
		e.Recommend = true
		e.Reason = "Запитання перевищує заданий поріг. Потрібне рішення власника."
	}
}

func trialEffect(ctx context.Context, q goalReader, brand, id string, at time.Time) (TrialEffect, error) {
	e := TrialEffect{Trial: id}
	var raw string
	if err := q.QueryRowContext(ctx, "SELECT protocol FROM producer_trials WHERE id=? AND brand_id=? AND created_at<=?", id, brand, FormatTime(at)).Scan(&raw); err != nil {
		return e, err
	}
	if err := json.Unmarshal([]byte(raw), &e.Protocol); err != nil {
		return e, err
	}
	p := e.Protocol
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return e, err
	}
	end, err := time.ParseInLocation(time.DateOnly, p.Deadline, loc)
	if err != nil {
		return e, err
	}
	end = end.AddDate(0, 0, 1)
	if !at.Before(end) {
		e.Final = true
		at = end.Add(-time.Millisecond)
	}
	e.At = FormatTime(at)
	rows, err := q.QueryContext(ctx, historicalSamples+`, releases AS (
 SELECT a.order_id,p.id,p.published_at,p.account_id,
 count(*) OVER(PARTITION BY a.order_id) copies,
 row_number() OVER(PARTITION BY a.order_id ORDER BY p.published_at,p.id) pos
 FROM producer_arms a JOIN producer_orders o ON o.id=a.order_id JOIN eligible p ON p.variant_id=o.variant_id WHERE a.trial_id=?4)
 SELECT a.pair_no,a.arm,a.order_id,o.account_id,a.genre,o.preset,a.day,coalesce(r.id,''),coalesce(r.account_id,''),coalesce(r.published_at,''),
 coalesce(r.copies,0),coalesce(s.hook,''),coalesce(k.genre,''),m.id,
 CASE ?5 WHEN 'retention' THEN m.retention_bp/100.0 WHEN 'subscribers' THEN m.subscribers_delta ELSE m.views END,
 (SELECT tolerance FROM metric_ages WHERE hours=?6)
 FROM producer_arms a JOIN producer_orders o ON o.id=a.order_id
 LEFT JOIN releases r ON r.order_id=a.order_id AND r.pos=1
 LEFT JOIN publication_snapshot s ON s.publication_id=r.id AND s.legacy=0
 LEFT JOIN publication_make k ON k.publication_id=r.id
 LEFT JOIN samples c ON c.publication_id=r.id AND c.hours=?6
 LEFT JOIN publication_metrics m ON m.id=c.metric_id
 WHERE a.trial_id=?4 AND o.brand_id=?1 ORDER BY a.pair_no,a.arm`, brand, "", e.At, id, p.Metric, p.Hours)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	for rows.Next() {
		var m PairEvidence
		var day, account, posted, hook, genre string
		var copies, tol int
		if err = rows.Scan(&m.Number, &m.Arm, &m.Order, &m.Account, &m.Genre, &m.Preset, &day, &m.Publication, &account, &posted, &copies, &hook, &genre, &m.MetricID, &m.Value, &tol); err != nil {
			return e, err
		}
		ts, parseErr := ParseTime(posted)
		switch {
		case copies == 0:
		case copies > 1:
			m.Problem = "Кілька публікацій"
		case parseErr != nil || ts.In(loc).Format(time.DateOnly) != day:
			m.Problem = "Зміна дня"
		case account != m.Account:
			m.Problem = "Зміна каналу"
		case HookArm(hook) != m.Arm:
			m.Problem = "Зміна вступу"
		case genre != "" && m.Genre != "" && genre != m.Genre:
			m.Problem = "Зміна жанру"
		}
		if parseErr != nil || ts.Add(time.Duration(p.Hours)*time.Hour+time.Duration(tol)*time.Second).After(at) {
			m.Value = nil
			m.MetricID = nil
		}
		e.Members = append(e.Members, m)
	}
	if err = rows.Err(); err != nil {
		return e, err
	}
	e.summarize()
	return e, nil
}

func (s *Store) ProducerEffect(ctx context.Context, brand, id string, at time.Time) (TrialEffect, error) {
	if at.IsZero() {
		return TrialEffect{}, errors.New("Укажіть дату зрізу.")
	}
	tx, err := s.reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return TrialEffect{}, err
	}
	defer tx.Rollback()
	return trialEffect(ctx, tx, brand, id, at)
}
