package db

import (
	"context"
	"time"
)

type Performance struct {
	ID        string `json:"id"`
	Brand     string `json:"brand"`
	BrandID   string `json:"brand_id"`
	Topic     string `json:"topic"`
	Angle     string `json:"angle"`
	Platform  string `json:"platform"`
	Handle    string `json:"handle"`
	Published string `json:"published_at"`
	Views     *int64 `json:"views"`
	Likes     *int64 `json:"likes"`
	Comments  *int64 `json:"comments"`
	Clicks    int64  `json:"clicks"`
}

type AccountHealth struct {
	ID       string `json:"id"`
	Brand    string `json:"brand"`
	Platform string `json:"platform"`
	Handle   string `json:"handle"`
	Health   string `json:"health_status"`
	Until    string `json:"cooldown_until"`
	Streak   int    `json:"zero_view_streak"`
}

type DayViews struct {
	Date  string `json:"date"`
	Views int64  `json:"views"`
}

type Insights struct {
	Private  int                     `json:"private"`
	Unlisted int                     `json:"unlisted"`
	Drafts   int                     `json:"drafts"`
	Unknown  int                     `json:"unknown"`
	Videos   []Performance           `json:"videos"`
	Accounts []AccountHealth         `json:"accounts"`
	Days     []DayViews              `json:"days"`
	Angles   map[string][]AngleScore `json:"angles"`
}

func (s *Store) Insights(ctx context.Context, now time.Time) (Insights, error) {
	out := Insights{Videos: []Performance{}, Accounts: []AccountHealth{}, Angles: map[string][]AngleScore{}}
	if err := s.reader.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility='private'),count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility='unlisted'),
 count(*) FILTER(WHERE status='DRAFT_UPLOADED' OR studio_visibility='draft'), count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility IS NULL)
 FROM publications WHERE status IN ('PUBLISHED','DRAFT_UPLOADED')`).Scan(&out.Private, &out.Unlisted, &out.Drafts, &out.Unknown); err != nil {
		return out, err
	}
	rows, err := s.reader.QueryContext(ctx, `SELECT p.id,b.name,b.id,coalesce(t.query,''),coalesce(a.angle_title,''),p.platform,pa.handle,p.published_at,
 m.views,m.likes,m.comments,coalesce((SELECT clicks FROM publication_metrics WHERE publication_id=p.id ORDER BY collected_at DESC,id DESC LIMIT 1),0)
 FROM publications p JOIN platform_accounts pa ON pa.id=p.account_id
 JOIN variants v ON v.id=p.variant_id JOIN brands b ON b.id=v.brand_id
 LEFT JOIN topic_angles a ON a.id=(SELECT id FROM topic_angles WHERE variant_id=v.id ORDER BY used_at DESC LIMIT 1)
 LEFT JOIN topics t ON t.id=a.topic_id
 LEFT`+latestViews+` WHERE p.status='PUBLISHED' AND p.studio_visibility='public' ORDER BY m.views DESC,p.published_at DESC,p.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Performance
		if err = rows.Scan(&v.ID, &v.Brand, &v.BrandID, &v.Topic, &v.Angle, &v.Platform, &v.Handle, &v.Published, &v.Views, &v.Likes, &v.Comments, &v.Clicks); err != nil {
			return out, err
		}
		out.Videos = append(out.Videos, v)
		out.Angles[v.BrandID] = nil
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	for id := range out.Angles {
		if out.Angles[id], err = s.AngleScores(ctx, id); err != nil {
			return out, err
		}
	}
	rows, err = s.reader.QueryContext(ctx, `SELECT a.id,b.name,a.platform,a.handle,a.health_status,coalesce(a.shield_until,''),a.zero_view_streak
 FROM platform_accounts a JOIN brands b ON a.brand_id=b.id ORDER BY b.name,a.platform,a.handle`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var a AccountHealth
		if err = rows.Scan(&a.ID, &a.Brand, &a.Platform, &a.Handle, &a.Health, &a.Until, &a.Streak); err != nil {
			return out, err
		}
		out.Accounts = append(out.Accounts, a)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	out.Days, err = s.viewHistory(ctx, now)
	return out, err
}

// Daily totals as known at UTC day end. Carry forward the latest observation even on quiet days.
func (s *Store) viewHistory(ctx context.Context, now time.Time) ([]DayViews, error) {
	start := now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -13)
	rows, err := s.reader.QueryContext(ctx, `WITH changes AS (
 SELECT substr(m.collected_at,1,10) day,m.views-lag(m.views,1,0) OVER
 (PARTITION BY m.publication_id ORDER BY m.collected_at,m.id) delta
 FROM publication_metrics m JOIN publications p ON p.id=m.publication_id
 WHERE p.status='PUBLISHED' AND p.studio_visibility='public' AND m.views IS NOT NULL AND m.collected_at<=?)
 SELECT max(day,?),sum(delta) FROM changes GROUP BY max(day,?)`, FormatTime(now), start.Format(time.DateOnly), start.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := map[string]int64{}
	for rows.Next() {
		var date string
		var delta int64
		if err = rows.Scan(&date, &delta); err != nil {
			return nil, err
		}
		changes[date] = delta
	}
	var total int64
	days := []DayViews{}
	for i := 0; i < 14; i++ {
		date := start.AddDate(0, 0, i).Format(time.DateOnly)
		total += changes[date]
		days = append(days, DayViews{date, total})
	}
	return days, rows.Err()
}
