package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

var ErrGoalConflict = errors.New("Цілі вже змінено в іншому вікні. Відкрийте актуальну версію.")

// ProducerGoal describes a planning preference. It never authorizes delivery.
type ProducerGoal struct {
	Enabled       bool     `json:"enabled"`
	Metric        string   `json:"metric"`
	Days          int      `json:"days"`
	Timezone      string   `json:"timezone"`
	Channels      []string `json:"channels"`
	Topics        []string `json:"topics"`
	Exclude       []string `json:"exclude"`
	Daily         int      `json:"daily"`
	ExperimentPct int      `json:"experiment_pct"`
	BudgetCents   int64    `json:"budget_cents"`
}

type GoalChange struct {
	Revision int64         `json:"revision"`
	Goal     *ProducerGoal `json:"goal,omitempty"`
	Restore  int64         `json:"restore,omitempty"`
}

type GoalView struct {
	Revision int64         `json:"revision"`
	Goal     ProducerGoal  `json:"goal"`
	Channels []GoalChannel `json:"channels"`
	Daily    int           `json:"effective_daily"`
	Blocked  string        `json:"blocked,omitempty"`
}

type GoalChannel struct {
	ID          string `json:"id"`
	Platform    string `json:"platform"`
	Handle      string `json:"handle"`
	Mission     string `json:"mission"`
	Limit       int    `json:"limit"`
	Reason      string `json:"reason"`
	Retention   bool   `json:"retention"`
	Subscribers bool   `json:"subscribers"`
}

// AllowsSpend checks only this goal's envelope. Global provider limits still apply.
func (v GoalView) AllowsSpend(usedCents int64, estimate *int64) bool {
	return v.Daily > 0 && estimate != nil && *estimate >= 0 && usedCents >= 0 &&
		usedCents <= v.Goal.BudgetCents && *estimate <= v.Goal.BudgetCents-usedCents
}

func (g *ProducerGoal) validate() error {
	if g.Days < 1 || g.Days > 31 || g.Daily < 1 || g.Daily > 1000 ||
		g.ExperimentPct < 0 || g.ExperimentPct > 100 || g.BudgetCents < 0 || g.BudgetCents > 100000000 {
		return errors.New("Перевірте тривалість плану, кількість відео, частку експериментів і бюджет.")
	}
	g.Timezone = strings.TrimSpace(g.Timezone)
	if _, err := time.LoadLocation(g.Timezone); err != nil || g.Timezone == "" || g.Timezone == "Local" {
		return errors.New("Укажіть часовий пояс, наприклад Europe/Kyiv.")
	}
	switch g.Metric {
	case "views", "retention", "subscribers", "profit":
	default:
		return errors.New("Оберіть основний показник.")
	}
	seen := map[string]bool{}
	for _, list := range [][]string{g.Topics, g.Exclude} {
		if len(list) > 100 {
			return errors.New("Дозволено до 100 рядків у кожному списку.")
		}
		for i, s := range list {
			s = strings.TrimSpace(s)
			key := strings.ToLower(s)
			if s == "" || utf8.RuneCountInString(s) > 120 || strings.ContainsAny(s, "\r\n") || seen[key] {
				return errors.New("Теми й виключення мають бути унікальні, до 120 символів кожна.")
			}
			list[i], seen[key] = s, true
		}
	}
	return nil
}

// A channel's current quota is authoritative. Never run the allocator from a settings read.
func goalChannels(ctx context.Context, q sqlQueryer, brand string, now time.Time) ([]GoalChannel, error) {
	rows, err := q.QueryContext(ctx, `WITH signals(account_id,r,n) AS (
 SELECT p.account_id,max(m.retention_bp IS NOT NULL),max(m.subscribers_delta IS NOT NULL)
 FROM publications p JOIN cohort_samples c ON c.publication_id=p.id
 JOIN publication_metrics m ON m.id=c.metric_id JOIN variants v ON v.id=p.variant_id
 JOIN publication_make k ON k.publication_id=p.id
 WHERE v.brand_id=?1 AND p.status='PUBLISHED' AND p.studio_visibility='public'
 AND c.hours=24 AND m.collected_at<=?2 GROUP BY p.account_id)
 SELECT a.id,a.platform,a.handle,a.mission,a.max_posts_per_day,a.lock_daily_limit,
 a.allocation_mode,a.health_status,a.account_status,b.status,r.enabled,r.max_daily_posts,
 EXISTS(SELECT 1 FROM channel_campaigns c WHERE c.channel_id=a.id AND c.active=1),
 coalesce(s.r,0),coalesce(s.n,0)
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id LEFT JOIN signals s ON s.account_id=a.id
 LEFT JOIN region_policies r ON r.region_code=a.region_code AND a.platform IN ('youtube','tiktok')
 WHERE a.brand_id=?1 ORDER BY a.platform,a.handle,a.id`, brand, FormatTime(now))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []GoalChannel{}
	for rows.Next() {
		var ch GoalChannel
		var lock *int
		var regionActive *bool
		var regionMax *int
		var mode, health, status, active, mission string
		var campaign bool
		if err := rows.Scan(&ch.ID, &ch.Platform, &ch.Handle, &mission, &ch.Limit, &lock, &mode, &health, &status, &active, &regionActive, &regionMax, &campaign, &ch.Retention, &ch.Subscribers); err != nil {
			return nil, err
		}
		ch.Mission = MissionLabel(mission)
		ch.Reason = "Чинна квота каналу"
		if regionMax != nil {
			ch.Reason = "Чинна квота GeoROI"
		}
		if mode == "manual" {
			ch.Reason = "Ручна квота"
		}
		if lock != nil {
			ch.Limit = min(ch.Limit, *lock)
			ch.Reason = "Ручна межа й чинна квота"
		}
		if regionMax != nil && *regionMax < ch.Limit {
			ch.Limit, ch.Reason = *regionMax, "Межа регіону GeoROI"
		}
		switch {
		case active != "ACTIVE":
			ch.Limit, ch.Reason = 0, "Бренд на паузі"
		case campaign:
			ch.Limit, ch.Reason = 0, "Кампанія клієнта"
		case regionActive != nil && !*regionActive:
			ch.Limit, ch.Reason = 0, "Регіон GeoROI вимкнено"
		case health != "HEALTHY":
			ch.Limit, ch.Reason = 0, "Shield призупинив планування"
		case status != "ACTIVE":
			ch.Limit, ch.Reason = 0, "Канал неактивний"
		case MissionGuarded(mission, campaign, status):
			ch.Limit, ch.Reason = 0, "Обмеження місії"
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

func (v *GoalView) evaluate(strict bool) error {
	available := map[string]GoalChannel{}
	for _, ch := range v.Channels {
		available[ch.ID] = ch
	}
	v.Daily, v.Blocked = 0, ""
	for _, id := range v.Goal.Channels {
		ch, ok := available[id]
		if !ok {
			if strict {
				return errors.New("Канал недоступний для цього бренду або повторюється.")
			}
			v.Blocked = "Склад каналів змінився. Перегляньте вибір."
			break
		}
		delete(available, id)
		if ch.Limit == 0 {
			continue
		}
		if v.Goal.Metric == "retention" && !ch.Retention {
			v.Blocked = "Бракує виміру утримання за 24 год на вибраному каналі. Додайте дані або оберіть перегляди."
		}
		if v.Goal.Metric == "subscribers" && !ch.Subscribers {
			v.Blocked = "Бракує зміни підписок за 24 год на вибраному каналі. Додайте дані або оберіть перегляди."
		}
		v.Daily += ch.Limit
	}
	if v.Goal.Metric == "profit" {
		v.Blocked = "Немає доходу й витрат за роликом. Оберіть інший показник."
	}
	if v.Goal.Enabled && strict && (v.Blocked != "" || len(v.Goal.Channels) == 0) {
		if v.Blocked != "" {
			return errors.New(v.Blocked)
		}
		return errors.New("Виберіть хоча б один канал.")
	}
	if v.Daily == 0 && v.Blocked == "" && v.Goal.Enabled {
		v.Blocked = "Наразі немає доступних каналів."
	}
	v.Daily = min(v.Goal.Daily, v.Daily)
	if !v.Goal.Enabled || v.Blocked != "" {
		v.Daily = 0
	}
	return nil
}

type goalReader interface {
	rowReader
	sqlQueryer
}

func readGoal(ctx context.Context, q goalReader, brand string, now time.Time) (GoalView, error) {
	var out GoalView
	var raw string
	err := q.QueryRowContext(ctx, `SELECT b.target_timezone,coalesce(g.revision,0),coalesce(g.rules,'')
 FROM brands b LEFT JOIN producer_goals g ON g.brand_id=b.id
 WHERE b.id=? ORDER BY g.revision DESC LIMIT 1`, brand).Scan(&out.Goal.Timezone, &out.Revision, &raw)
	if err != nil {
		return out, err
	}
	if out.Revision == 0 {
		out.Goal.Metric, out.Goal.Daily, out.Goal.Days = "views", 1, 7
	} else if err = json.Unmarshal([]byte(raw), &out.Goal); err != nil {
		return out, err
	}
	out.Channels, err = goalChannels(ctx, q, brand, now)
	if err != nil {
		return out, err
	}
	err = out.evaluate(false)
	return out, err
}

func (s *Store) GetProducerGoal(ctx context.Context, brand string, now time.Time) (GoalView, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return GoalView{}, err
	}
	defer tx.Rollback()
	return readGoal(ctx, tx, brand, now)
}

// SaveProducerGoal serializes compare-and-append with channel changes.
func (s *Store) SaveProducerGoal(ctx context.Context, brand string, change GoalChange, now time.Time) (GoalView, error) {
	var out GoalView
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		current, err := readGoal(ctx, c, brand, now)
		if err != nil {
			return err
		}
		if change.Revision != current.Revision {
			return ErrGoalConflict
		}
		switch {
		case change.Goal != nil && change.Restore == 0:
			current.Goal = *change.Goal
		case change.Goal == nil && change.Restore > 0 && change.Restore < current.Revision:
			var raw string
			if err = c.QueryRowContext(ctx, `SELECT rules FROM producer_goals WHERE brand_id=? AND revision=?`, brand, change.Restore).Scan(&raw); err != nil {
				return err
			}
			if err = json.Unmarshal([]byte(raw), &current.Goal); err != nil {
				return err
			}
		default:
			return errors.New("Оберіть цілі або попередню версію.")
		}
		if err = current.Goal.validate(); err != nil {
			return err
		}
		if err = current.evaluate(true); err != nil {
			return err
		}
		raw, err := json.Marshal(current.Goal)
		if err != nil {
			return err
		}
		current.Revision++
		_, err = c.ExecContext(ctx, `INSERT INTO producer_goals(brand_id,revision,rules,saved_at) VALUES(?,?,?,?)`, brand, current.Revision, string(raw), FormatTime(now))
		if err == nil {
			out = current
		}
		return err
	})
	return out, err
}
