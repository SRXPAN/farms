package db

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

type Channel struct {
	ID          string `json:"id"`
	Brand       string `json:"brand_id"`
	Platform    string `json:"platform"`
	URL         string `json:"channel_url"`
	Last        string `json:"last_polled_at"`
	Status      string `json:"status"`
	Minutes     int    `json:"poll_interval_min"` // 0 = only by hand, see SourceSettings
	BrandActive bool   `json:"brand_active"`
	Paused      bool   `json:"paused"`
	RetryAt     string `json:"retry_at,omitempty"`
	Failures    int    `json:"poll_failures"`
}

var channelPattern = regexp.MustCompile(`^https://(?:www\.)?(youtube\.com|tiktok\.com)/(@[A-Za-z0-9._-]{1,100}|channel/[A-Za-z0-9_-]+)(/videos)?/?$`)

func (s *Store) AddChannel(ctx context.Context, brand, raw string, minutes int) (string, error) {
	m := channelPattern.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil {
		return "", errors.New("expected HTTPS YouTube or TikTok channel URL")
	}
	platform := strings.TrimSuffix(m[1], ".com")
	path := m[2]
	if strings.HasPrefix(path, "@") {
		path = strings.ToLower(path)
	}
	if platform == "tiktok" && !strings.HasPrefix(path, "@") {
		return "", errors.New("expected TikTok handle")
	}
	url := "https://www." + m[1] + "/" + path
	if platform == "youtube" {
		url += "/videos"
	}
	id := "ch_" + shortHashHex(brand+"|"+url, 20)
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return c.QueryRowContext(ctx, `INSERT INTO source_channels(id,brand_id,platform,channel_url,poll_interval_min)
 VALUES(?,?,?,?,?) ON CONFLICT(brand_id,platform,channel_url) DO UPDATE SET poll_interval_min=excluded.poll_interval_min RETURNING id`, id, brand, platform, url, minutes).Scan(&id)
	})
	return id, err
}

func (s *Store) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT c.id,c.brand_id,c.platform,c.channel_url,coalesce(c.last_polled_at,''),CASE WHEN b.status='ACTIVE' THEN c.status ELSE 'PAUSED' END,coalesce(ss.poll_every_min,c.poll_interval_min),b.status='ACTIVE',c.status='PAUSED',coalesce(c.retry_at,''),c.poll_failures FROM source_channels c JOIN brands b ON b.id=c.brand_id LEFT JOIN source_settings ss ON ss.brand_id=c.brand_id ORDER BY last_polled_at,c.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		var v Channel
		if err = rows.Scan(&v.ID, &v.Brand, &v.Platform, &v.URL, &v.Last, &v.Status, &v.Minutes, &v.BrandActive, &v.Paused, &v.RetryAt, &v.Failures); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) growthUpdate(ctx context.Context, q string, args ...any) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		r, e := c.ExecContext(ctx, q, args...)
		if e != nil {
			return e
		}
		n, e := r.RowsAffected()
		if e == nil && n == 0 {
			return sql.ErrNoRows
		}
		return e
	})
}

func (s *Store) SetChannel(ctx context.Context, id, status string) error {
	switch status {
	case "ACTIVE", "PAUSED":
		return s.growthUpdate(ctx, "UPDATE source_channels SET status=? WHERE id=?", status, id)
	case "DELETE":
		return s.growthUpdate(ctx, "DELETE FROM source_channels WHERE id=?", id)
	}
	return errors.New("invalid channel action")
}

func (s *Store) MarkPoll(ctx context.Context, id string, now time.Time) error {
	return s.growthUpdate(ctx, "UPDATE source_channels SET last_polled_at=?,retry_at=NULL,poll_failures=0 WHERE id=? AND status='ACTIVE'", FormatTime(now), id)
}

func (s *Store) SetAutoTopic(ctx context.Context, id string, on bool, posts, minShots int, sharing ...bool) error {
	if len(sharing) > 0 {
		return s.growthUpdate(ctx, "UPDATE topics SET autopilot_enabled=?,posts_per_day=?,min_clean_shots=?,share_footage=? WHERE id=?", on, posts, minShots, sharing[0], id)
	}
	return s.growthUpdate(ctx, "UPDATE topics SET autopilot_enabled=?,posts_per_day=?,min_clean_shots=? WHERE id=?", on, posts, minShots, id)
}

// topicPrioritySQL is the queue priority of a topic (aliases t, b): the most urgent non-banned
// channel of its brand, P4 when it has none. Autopilot topics run P1 first, then by last run.
const topicPrioritySQL = `coalesce((SELECT min(qa.priority) FROM platform_accounts qa
 WHERE qa.brand_id=b.id AND qa.account_status!='BANNED'),4)`

type AutoTopic struct {
	ID, Zone, Last, Preset   string
	Posts, Min, Clean, Fresh int // Fresh shots have never been used in a video
}

func (s *Store) AutoTopics(ctx context.Context) ([]AutoTopic, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT t.id,b.target_timezone,coalesce(t.last_run_at,''),t.posts_per_day,t.min_clean_shots,
 (SELECT count(*) FROM editorial_pool sh WHERE sh.topic_id=t.id AND uses<3),
 (SELECT count(*) FROM editorial_pool sh WHERE sh.topic_id=t.id AND uses=0),
 coalesce(t.target_duration_preset,b.target_duration_preset)
 FROM topics t JOIN brands b ON b.id=t.brand_id WHERE t.autopilot_enabled=1 AND b.status='ACTIVE'
 AND (t.id NOT GLOB 'top_feed_*' OR t.last_run_at IS NULL
 OR EXISTS(SELECT 1 FROM variants v JOIN source_clips c ON c.id=v.clip_id WHERE c.source_id='src_'||t.id
 AND (v.status IN ('MUTATED','RENDERED') OR (v.status='READY' AND EXISTS(
 SELECT 1 FROM platform_accounts pa WHERE pa.brand_id=b.id AND pa.account_status IN ('ACTIVE','WARMING_UP')
 AND `+geoEligible+` AND NOT EXISTS(SELECT 1 FROM publications p
 WHERE p.variant_id=v.id AND p.account_id=pa.id AND p.status!='SUPERSEDED'))))))
 ORDER BY `+topicPrioritySQL+`,t.last_run_at,t.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AutoTopic
	for rows.Next() {
		var t AutoTopic
		if err = rows.Scan(&t.ID, &t.Zone, &t.Last, &t.Posts, &t.Min, &t.Clean, &t.Fresh, &t.Preset); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CanRunTopic checks whether an autopilot topic is eligible for a new slot right now
// WITHOUT deducting its quota before a variant is actually created.
func (s *Store) CanRunTopic(ctx context.Context, t AutoTopic, now time.Time) (bool, error) {
	loc, err := time.LoadLocation(t.Zone)
	if err != nil {
		return false, err
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	end := start.AddDate(0, 0, 1)
	if t.Posts < 1 || t.Posts > 20 {
		return false, errors.New("invalid topic quota")
	}
	width := end.Sub(start) / time.Duration(t.Posts)
	slot := start.Add(width * (now.Sub(start) / width))
	since := now.Add(-30 * time.Minute)
	var n int
	err = s.reader.QueryRowContext(ctx, `SELECT count(*) FROM variants v JOIN source_clips c ON c.id=v.clip_id WHERE c.source_id=? AND v.created_at>=? AND v.created_at<?`, TopicSourceID(t.ID), FormatTime(start), FormatTime(end)).Scan(&n)
	if err != nil || n >= t.Posts {
		return false, err
	}
	var eligible int
	// Feed topics get one brand-local day to create one variant. This guard
	// does not affect finishing, reviewing or publishing that variant later.
	err = s.reader.QueryRowContext(ctx, `SELECT count(*) FROM topics t WHERE id=? AND autopilot_enabled=1 AND
 (last_run_at IS NULL OR (last_run_at<? AND last_run_at<=?)) AND posts_per_day=? AND min_clean_shots=?
 AND (t.id NOT GLOB 'top_feed_*' OR (last_run_at IS NULL AND created_at>=? AND created_at<?
 AND EXISTS (SELECT 1 FROM feed_items i JOIN brand_feeds f ON f.id=i.feed_id
 WHERE i.topic_id=t.id AND i.status='PROMOTED' AND f.status='ACTIVE' AND f.auto_autopilot=1)
 AND NOT EXISTS (SELECT 1 FROM variants v JOIN source_clips c ON c.id=v.clip_id WHERE c.source_id=?)))`,
		t.ID, FormatTime(slot), FormatTime(since), t.Posts, t.Min, FormatTime(start), FormatTime(end), TopicSourceID(t.ID)).Scan(&eligible)
	return eligible > 0, err
}

// MarkTopicRan records the topic slot timestamp after a variant has actually been created.
func (s *Store) MarkTopicRan(ctx context.Context, topicID string, now time.Time) error {
	return s.growthUpdate(ctx, `UPDATE topics SET last_run_at=? WHERE id=? AND autopilot_enabled=1`, FormatTime(now), topicID)
}

func (s *Store) ReadyAutoVariants(ctx context.Context) (map[string]bool, error) {
	return s.idSet(ctx, `SELECT a.variant_id FROM topic_angles a JOIN topics t ON t.id=a.topic_id
 JOIN brands b ON b.id=t.brand_id JOIN variants v ON v.id=a.variant_id
 WHERE (t.autopilot_enabled=1 OR v.geo_source_publication IS NOT NULL) AND b.status='ACTIVE' AND v.status='READY'
 AND EXISTS(SELECT 1 FROM platform_accounts pa WHERE pa.brand_id=b.id AND pa.account_status IN ('ACTIVE','WARMING_UP')
 AND `+geoEligible+`
 AND NOT EXISTS(SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.account_id=pa.id AND p.status!='SUPERSEDED'))`)
}

// UnfinishedAutoVariants finds videos of autopilot topics waiting in a calm checkpoint after a
// crash or a transient failure. Operator drafts and videos inside their backoff stay untouched.
func (s *Store) UnfinishedAutoVariants(ctx context.Context, now time.Time) (map[string]bool, error) {
	return s.idSet(ctx, `SELECT v.id FROM variants v JOIN source_clips c ON c.id=v.clip_id
 JOIN sources s ON s.id=c.source_id JOIN topics t ON s.origin_platform='topic' AND t.id=s.external_id
 JOIN brands b ON b.id=t.brand_id
 WHERE (t.autopilot_enabled=1 OR v.geo_source_publication IS NOT NULL) AND b.status='ACTIVE' AND v.storyboard_hold=0 AND v.status IN ('MUTATED','RENDERED')
 AND (v.geo_targets IS NULL OR EXISTS (SELECT 1 FROM platform_accounts pa WHERE pa.brand_id=b.id
 AND pa.account_status IN ('ACTIVE','WARMING_UP') AND `+geoEligible+`))
 AND (v.next_retry_at IS NULL OR v.next_retry_at<=?)`, FormatTime(now))
}

func (s *Store) idSet(ctx context.Context, query string, args ...any) (map[string]bool, error) {
	rows, err := s.reader.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := map[string]bool{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}
