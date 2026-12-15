package db

import (
	"context"
	"database/sql"
	"time"
)

// Digest holds the numbers of one evening report. Daily values cover [since, now].
type Digest struct {
	Generated, Passed, Failed                     int
	Published, Private, Unlisted, Unknown, Drafts int
	Views, NewViews                               int64
	Clicks, NewClicks                             int64
	Queued, Review, Stuck                         int // current state
	Check                                         int // publications to verify in Studio
	Accounts                                      int
	Paused                                        []string // accounts held by Shadowban Shield
	AutoTopics, HandsOff                          int
}

// ZeroTouch counts topics on autopilot and those that also publish without manual approval.
func (s *Store) ZeroTouch(ctx context.Context) (auto, handsOff int, err error) {
	err = s.reader.QueryRowContext(ctx, `SELECT count(*),
 coalesce(sum(coalesce(t.auto_approve_policy,b.auto_approve_policy)='qc_pass'),0)
 FROM topics t JOIN brands b ON b.id=t.brand_id WHERE t.autopilot_enabled=1 AND b.status='ACTIVE'`).Scan(&auto, &handsOff)
	return auto, handsOff, err
}

// Digest collects the report. Growth is the newest measurement minus the last one before since.
func (s *Store) Digest(ctx context.Context, since, now time.Time) (Digest, error) {
	var d Digest
	from, to := FormatTime(since), FormatTime(now)
	for _, q := range []struct {
		sql  string
		args []any
		dst  []any
	}{
		{"SELECT count(*) FROM variants WHERE created_at BETWEEN ? AND ?", []any{from, to}, []any{&d.Generated}},
		{`SELECT coalesce(sum(qc_status='PASSED'),0),coalesce(sum(qc_status='FAILED'),0) FROM variants
 WHERE json_extract(qc_report,'$.checked_at') BETWEEN ? AND ?`, []any{from, to}, []any{&d.Passed, &d.Failed}},
		{`SELECT count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility='public'),
 count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility='private'), count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility='unlisted'),
 count(*) FILTER(WHERE status='PUBLISHED' AND studio_visibility IS NULL),count(*) FILTER(WHERE status='DRAFT_UPLOADED' OR (status='PUBLISHED' AND studio_visibility='draft'))
 FROM publications WHERE published_at BETWEEN ? AND ?`, []any{from, to}, []any{&d.Published, &d.Private, &d.Unlisted, &d.Unknown, &d.Drafts}},
		{`SELECT coalesce(sum(latest),0),coalesce(sum(latest-coalesce(earlier,0)),0) FROM (SELECT
 (SELECT views FROM publication_metrics WHERE publication_id=p.id AND views IS NOT NULL ORDER BY collected_at DESC,id DESC LIMIT 1) latest,
 (SELECT views FROM publication_metrics WHERE publication_id=p.id AND views IS NOT NULL AND collected_at<? ORDER BY collected_at DESC,id DESC LIMIT 1) earlier
 FROM publications p WHERE status='PUBLISHED' AND studio_visibility='public')`, []any{from}, []any{&d.Views, &d.NewViews}},
		{`SELECT coalesce(sum(latest),0),coalesce(sum(latest-coalesce(earlier,0)),0) FROM (SELECT
 pc.clicks latest, CASE WHEN pc.tracked THEN (SELECT count(*) FROM tracker_events WHERE origin=p.tracker_origin AND slug=p.redirect_slug AND kind='click' AND occurred_at>=p.published_at AND occurred_at<?)
 ELSE (SELECT clicks FROM publication_metrics WHERE publication_id=p.id AND (origin='manual' OR origin='legacy') AND collected_at<? ORDER BY collected_at DESC,id DESC LIMIT 1) END earlier
 FROM publications p JOIN public_clicks pc ON p.id=pc.id)`, []any{from, from}, []any{&d.Clicks, &d.NewClicks}},
		{"SELECT coalesce(sum(status='REVIEW_BUFFER'),0),coalesce(sum(status IN ('FAILED','QUARANTINE')),0) FROM variants", nil, []any{&d.Review, &d.Stuck}},
		{`SELECT coalesce(sum(status='SCHEDULED'),0),coalesce(sum(status IN ('ACTION_REQUIRED','NEEDS_HUMAN')),0)
 FROM publications`, nil, []any{&d.Queued, &d.Check}},
	} {
		if err := s.reader.QueryRowContext(ctx, q.sql, q.args...).Scan(q.dst...); err != nil {
			return d, err
		}
	}
	health, err := s.Health(ctx, "")
	if err != nil {
		return d, err
	}
	d.Accounts = len(health)
	for _, h := range health {
		if h.Status == "COOLDOWN" {
			d.Paused = append(d.Paused, h.ID)
		}
	}
	d.AutoTopics, d.HandsOff, err = s.ZeroTouch(ctx)
	return d, err
}

// DigestSent reports whether the evening report of a local day was delivered.
func (s *Store) DigestSent(ctx context.Context, day string) (bool, error) {
	var sent bool
	err := s.reader.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM telegram_digests WHERE day=?)", day).Scan(&sent)
	return sent, err
}

// MarkDigest keeps the delivery across restarts.
func (s *Store) MarkDigest(ctx context.Context, day string, now time.Time) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "INSERT INTO telegram_digests(day,sent_at) VALUES(?,?) ON CONFLICT DO NOTHING", day, FormatTime(now))
		return err
	})
}
