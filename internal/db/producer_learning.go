package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

type LearningDecision struct {
	Trial    string       `json:"trial"`
	Revision int          `json:"revision"`
	Action   string       `json:"action"`
	Review   string       `json:"review"`
	Evidence *TrialEffect `json:"evidence,omitempty"`
}
type PlanDelta struct {
	Day     string `json:"day"`
	Topic   string `json:"topic"`
	Channel string `json:"channel"`
	Before  string `json:"before"`
	After   string `json:"after"`
}
type LearningView struct {
	Result   TrialEffect      `json:"result"`
	Decision LearningDecision `json:"decision"`
	Enabled  bool             `json:"enabled"`
	Changes  []PlanDelta      `json:"changes"`
}

func decisionAt(ctx context.Context, q goalReader, brand, id string, at time.Time) (LearningDecision, error) {
	d := LearningDecision{Trial: id}
	var raw string
	err := q.QueryRowContext(ctx, `SELECT l.revision,l.action,l.review_at,l.evidence FROM producer_learning l JOIN producer_trials t ON t.id=l.trial_id
 WHERE t.brand_id=? AND t.id=? AND l.decided_at<=? ORDER BY revision DESC LIMIT 1`, brand, id, FormatTime(at)).Scan(&d.Revision, &d.Action, &d.Review, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	return d, json.Unmarshal([]byte(raw), &d.Evidence)
}

func scopeMatches(ctx context.Context, q goalReader, e TrialEffect, r PlanRow, metric string) (bool, error) {
	if !e.Recommend || metric != e.Protocol.Metric || r.TopicID == "" || len(e.Members) == 0 {
		return false, nil
	}
	var genre string
	var seconds int
	if err := q.QueryRowContext(ctx, `SELECT coalesce((SELECT genre FROM topic_editorial WHERE topic_id=?),''),coalesce(lock_format_sec,format_sec,40) FROM platform_accounts WHERE id=?`, r.TopicID, r.Account).Scan(&genre, &seconds); err != nil {
		return false, err
	}
	for _, m := range e.Members {
		if m.Account != r.Account || m.Genre != genre || m.Preset != GeoPreset(seconds) {
			return false, nil
		}
	}
	return true, nil
}

func (s *Store) DecideLearning(ctx context.Context, brand string, in LearningDecision, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		if in.Action == "approved" {
			if err := producerEnabled(ctx, c, brand, now); err != nil {
				return err
			}
		}
		prev, err := decisionAt(ctx, c, brand, in.Trial, now)
		if err != nil {
			return err
		}
		if in.Revision != prev.Revision {
			return ErrPlanConflict
		}
		var evidence TrialEffect
		review := prev.Review
		if in.Action == "revoked" && prev.Action == "approved" {
			evidence = *prev.Evidence
		} else {
			if prev.Revision != 0 || (in.Action != "approved" && in.Action != "rejected") {
				return ErrPlanConflict
			}
			evidence, err = trialEffect(ctx, c, brand, in.Trial, now)
			if err != nil {
				return err
			}
			if !evidence.Final {
				return ErrTrialConflict
			}
			if in.Action == "approved" {
				editor, err := readEditor(ctx, c, brand)
				if err != nil {
					return err
				}
				if !editor.Feedback || !evidence.Recommend {
					return ErrTrialConflict
				}
				first := evidence.Members[0]
				for _, m := range evidence.Members {
					if m.Account != first.Account || m.Genre != first.Genre || m.Preset != first.Preset {
						return errors.New("Для правила потрібна окрема перевірка одного каналу, жанру й формату.")
					}
				}
			}
			cutoff, err := ParseTime(evidence.At)
			if err != nil {
				return err
			}
			review = FormatTime(cutoff.AddDate(0, 0, 30))
			if in.Action == "approved" && review <= FormatTime(now) {
				return errors.New("Строк переоцінки минув. Потрібна нова перевірка.")
			}
		}
		raw, err := json.Marshal(evidence)
		if err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "INSERT INTO producer_learning(trial_id,revision,action,evidence,decided_at,review_at) VALUES(?,?,?,?,?,?)", in.Trial, in.Revision+1, in.Action, string(raw), FormatTime(now), review)
		return err
	})
}

func applicableRule(ctx context.Context, q goalReader, brand, id, metric string, r PlanRow, now time.Time) (bool, error) {
	if id == "" {
		return false, nil
	}
	editor, err := readEditor(ctx, q, brand)
	if err != nil || !editor.Feedback {
		return false, err
	}
	d, err := decisionAt(ctx, q, brand, id, now)
	if err != nil || d.Action != "approved" || d.Review <= FormatTime(now) {
		return false, err
	}
	return scopeMatches(ctx, q, *d.Evidence, r, metric)
}

func attachLearning(ctx context.Context, q goalReader, brand string, p *ProducerPlan, now time.Time) error {
	rows, err := q.QueryContext(ctx, `SELECT t.id FROM producer_trials t JOIN producer_learning l ON t.id=l.trial_id
 WHERE t.brand_id=? AND l.action='approved' AND l.review_at>? ORDER BY l.decided_at DESC,t.id`, brand, FormatTime(now))
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for i, r := range p.Rows {
		if r.Pinned || r.TopicID == "" {
			continue
		}
		p.Rows[i].Rule = ""
		for _, id := range ids {
			ok, err := applicableRule(ctx, q, brand, id, p.Metric, r, now)
			if err != nil {
				return err
			}
			if ok {
				p.Rows[i].Rule = id
				break
			}
		}
	}
	return nil
}

func (s *Store) LearningPreview(ctx context.Context, brand, id string, at, now time.Time) (LearningView, error) {
	var out LearningView
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	out.Result, err = trialEffect(ctx, tx, brand, id, at)
	if err != nil {
		return out, err
	}
	out.Decision, err = decisionAt(ctx, tx, brand, id, at)
	if err != nil {
		return out, err
	}
	if at.Before(now) {
		return out, nil
	}
	editor, err := readEditor(ctx, tx, brand)
	if err != nil {
		return out, err
	}
	out.Enabled = editor.Feedback
	if !out.Enabled || !out.Result.Recommend {
		return out, nil
	}
	v, err := readPlans(ctx, tx, brand)
	if err != nil || v.Current == nil {
		return out, err
	}
	old := *v.Current
	for _, o := range v.Orders {
		if o.Revision == old.Revision && o.State != "failed" && o.State != "cancelled" {
			for i := range old.Rows {
				if old.Rows[i].Key == o.Key {
					old.Rows[i].Pinned = false
				}
			}
		}
	}
	p, err := buildDraft(ctx, tx, brand, old, PlanChange{Action: "generate"}, now)
	if err != nil {
		return out, err
	}
	for _, r := range p.Rows {
		if r.Pinned || r.TopicID == "" {
			continue
		}
		ok, err := scopeMatches(ctx, tx, out.Result, r, p.Metric)
		if err != nil {
			return out, err
		}
		if ok {
			out.Changes = append(out.Changes, PlanDelta{r.Day, r.Topic, r.Channel, "Вільний вступ", "Запитання"})
		}
	}
	return out, nil
}
