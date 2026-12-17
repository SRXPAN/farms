package db

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"farms/internal/models"
)

// BrandFeed configures one open-source news/trend source linked to a brand.
type BrandFeed struct {
	ID              string `json:"id"`
	BrandID         string `json:"brand_id"`
	Provider        string `json:"provider"`
	Target          string `json:"target"`
	Geo             string `json:"geo"`
	PollIntervalMin int    `json:"poll_interval_min"`
	Status          string `json:"status"`
	LastPolledAt    string `json:"last_polled_at"`
	LastError       string `json:"last_error"`
	BrandActive     bool   `json:"brand_active"`
	AutoDraft       bool   `json:"auto_draft"`
}

// FeedItem represents one deduplicated news/trend event fetched from a BrandFeed.
type FeedItem struct {
	ID          string `json:"id"`
	FeedID      string `json:"feed_id"`
	BrandID     string `json:"brand_id"`
	Provider    string `json:"provider"`
	ExternalID  string `json:"external_id"`
	Title       string `json:"title"`
	URL         string `json:"url"`
	Summary     string `json:"summary"`
	PublishedAt string `json:"published_at"`
	TopicID     string `json:"topic_id,omitempty"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

var (
	feedTargetRe = regexp.MustCompile(`^[A-Za-z0-9._-]{0,64}$`)
	feedDigitsRe = regexp.MustCompile(`^[0-9]{1,12}$`)
	feedGeoRe    = regexp.MustCompile(`^[A-Z]{2}$`)
)

func ValidateFeedInput(provider, target, geo string, interval int) (string, string, int, error) {
	target = strings.TrimSpace(target)
	geo = strings.ToUpper(strings.TrimSpace(geo))
	if geo == "" {
		geo = "US"
	}
	if !feedGeoRe.MatchString(geo) {
		return "", "", 0, errors.New("geo має бути 2-літерним кодом країни (напр. US, UA, PL)")
	}
	if interval == 0 {
		interval = 180
	}
	if interval < 15 || interval > 10080 {
		return "", "", 0, errors.New("інтервал опитування має бути 15..10080 хв")
	}
	switch provider {
	case "gamerpower", "hackernews":
		if !feedTargetRe.MatchString(target) {
			return "", "", 0, errors.New("некоректний фільтр target")
		}
	case "steam_news":
		if !feedDigitsRe.MatchString(target) {
			return "", "", 0, errors.New("для steam_news потрібен числовий Steam AppID (напр. 730 або 271590)")
		}
	case "reddit_json":
		target = strings.TrimPrefix(strings.TrimPrefix(target, "/r/"), "r/")
		if len(target) < 2 || !feedTargetRe.MatchString(target) {
			return "", "", 0, errors.New("для reddit_json потрібна назва сабредіту (напр. artificial або gaming)")
		}
	case "google_trends_rss":
		target = ""
	default:
		return "", "", 0, errors.New("невідомий провайдер фіду")
	}
	return target, geo, interval, nil
}

// FeedTitleFingerprint normalizes an event headline for cross-feed deduplication.
func FeedTitleFingerprint(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})
	return shortHashHex(strings.Join(words, " "), 24)
}

func (s *Store) AddBrandFeed(ctx context.Context, brandID, provider, target, geo string, interval int, now time.Time) (BrandFeed, error) {
	if !models.IsValidSafeID(brandID) {
		return BrandFeed{}, errors.New("некоректний brand_id")
	}
	target, geo, interval, err := ValidateFeedInput(provider, target, geo, interval)
	if err != nil {
		return BrandFeed{}, err
	}
	id := "feed_" + shortHashHex(brandID+"|"+provider+"|"+strings.ToLower(target)+"|"+geo, 16)
	ts := FormatTime(now)
	var autoInt int
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		return c.QueryRowContext(ctx, `
INSERT INTO brand_feeds(id, brand_id, provider, target, geo, poll_interval_min, status, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, 'ACTIVE', ?, ?)
ON CONFLICT(brand_id, provider, target, geo) DO UPDATE SET
	poll_interval_min=excluded.poll_interval_min, status='ACTIVE', updated_at=excluded.updated_at
RETURNING id, auto_draft`, id, brandID, provider, target, geo, interval, ts, ts).Scan(&id, &autoInt)
	})
	if err != nil {
		return BrandFeed{}, err
	}
	return BrandFeed{ID: id, BrandID: brandID, Provider: provider, Target: target, Geo: geo, PollIntervalMin: interval, Status: "ACTIVE", BrandActive: true, AutoDraft: autoInt == 1}, nil
}

func (s *Store) ListBrandFeeds(ctx context.Context) ([]BrandFeed, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT f.id, f.brand_id, f.provider, f.target, f.geo, f.poll_interval_min, f.status,
       coalesce(f.last_polled_at,''), f.last_error, b.status='ACTIVE', f.auto_draft
FROM brand_feeds f JOIN brands b ON b.id=f.brand_id
ORDER BY f.created_at DESC, f.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BrandFeed{}
	for rows.Next() {
		var f BrandFeed
		var autoInt int
		if err := rows.Scan(&f.ID, &f.BrandID, &f.Provider, &f.Target, &f.Geo, &f.PollIntervalMin, &f.Status, &f.LastPolledAt, &f.LastError, &f.BrandActive, &autoInt); err != nil {
			return nil, err
		}
		f.AutoDraft = autoInt == 1
		out = append(out, f)
	}
	return out, rows.Err()
}

func (s *Store) SetBrandFeedAutoDraft(ctx context.Context, id string, autoDraft bool, now time.Time) error {
	if !models.IsValidSafeID(id) {
		return errors.New("invalid feed id")
	}
	v := 0
	if autoDraft {
		v = 1
	}
	return s.growthUpdate(ctx, `UPDATE brand_feeds SET auto_draft=?, updated_at=? WHERE id=?`, v, FormatTime(now), id)
}

func (s *Store) SetBrandFeedStatus(ctx context.Context, id, action string, now time.Time) error {
	if !models.IsValidSafeID(id) {
		return errors.New("invalid feed id")
	}
	switch action {
	case "ACTIVE", "PAUSED":
		return s.growthUpdate(ctx, `UPDATE brand_feeds SET status=?, updated_at=? WHERE id=?`, action, FormatTime(now), id)
	case "DELETE":
		return s.growthUpdate(ctx, `DELETE FROM brand_feeds WHERE id=?`, id)
	default:
		return errors.New("invalid feed action")
	}
}

func (s *Store) MarkFeedPolled(ctx context.Context, feedID, errMsg string, now time.Time) error {
	ts := FormatTime(now)
	if strings.TrimSpace(errMsg) != "" {
		return s.growthUpdate(ctx, `UPDATE brand_feeds SET last_error=?, updated_at=? WHERE id=?`, strings.TrimSpace(errMsg), ts, feedID)
	}
	return s.growthUpdate(ctx, `UPDATE brand_feeds SET last_polled_at=?, last_error='', updated_at=? WHERE id=?`, ts, ts, feedID)
}

// UpsertFeedItems inserts only genuinely new events (deduplicated by external_id and brand title fingerprint).
func (s *Store) UpsertFeedItems(ctx context.Context, feed BrandFeed, incoming []FeedItem, now time.Time) ([]FeedItem, error) {
	if len(incoming) == 0 {
		return nil, nil
	}
	ts := FormatTime(now)
	var added []FeedItem
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for _, it := range incoming {
			title := strings.TrimSpace(it.Title)
			ext := strings.TrimSpace(it.ExternalID)
			if title == "" || ext == "" {
				continue
			}
			fp := FeedTitleFingerprint(title)
			var exists int
			if err := c.QueryRowContext(ctx,
				`SELECT count(*) FROM feed_items WHERE (feed_id=? AND external_id=?) OR (brand_id=? AND title_fp=?)`,
				feed.ID, ext, feed.BrandID, fp).Scan(&exists); err != nil {
				return err
			}
			if exists > 0 {
				continue
			}
			id := "fi_" + shortHashHex(feed.ID+"|"+ext, 16)
			var pub any
			if strings.TrimSpace(it.PublishedAt) != "" {
				pub = strings.TrimSpace(it.PublishedAt)
			}
			if _, err := c.ExecContext(ctx, `
INSERT INTO feed_items(id, feed_id, brand_id, external_id, title, title_fp, url, summary, published_at, status, created_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, 'NEW', ?)`,
				id, feed.ID, feed.BrandID, ext, title, fp, strings.TrimSpace(it.URL), strings.TrimSpace(it.Summary), pub, ts); err != nil {
				return err
			}
			it.ID, it.FeedID, it.BrandID, it.Provider, it.Status, it.CreatedAt = id, feed.ID, feed.BrandID, feed.Provider, "NEW", ts
			added = append(added, it)
		}
		return nil
	})
	return added, err
}

func (s *Store) ListFeedItems(ctx context.Context, brandID string, limit int) ([]FeedItem, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	rows, err := s.reader.QueryContext(ctx, `
SELECT i.id, i.feed_id, i.brand_id, f.provider, i.external_id, i.title, i.url, i.summary,
       coalesce(i.published_at,''), coalesce(i.topic_id,''), i.status, i.created_at
FROM feed_items i JOIN brand_feeds f ON f.id=i.feed_id
WHERE (?1='' OR i.brand_id=?1) AND i.status != 'DISMISSED'
ORDER BY i.created_at DESC, i.id ASC LIMIT ?2`, strings.TrimSpace(brandID), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeedItem{}
	for rows.Next() {
		var it FeedItem
		if err := rows.Scan(&it.ID, &it.FeedID, &it.BrandID, &it.Provider, &it.ExternalID, &it.Title, &it.URL, &it.Summary, &it.PublishedAt, &it.TopicID, &it.Status, &it.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// PromoteFeedItemToTopic turns a feed event into a draft Topic (autopilot_enabled=0) linked to the brand.
func (s *Store) PromoteFeedItemToTopic(ctx context.Context, itemID string, now time.Time) (Topic, error) {
	if !models.IsValidSafeID(itemID) {
		return Topic{}, errors.New("invalid feed item id")
	}
	var brandID, title, existingTopic string
	err := s.reader.QueryRowContext(ctx,
		`SELECT brand_id, title, coalesce(topic_id,'') FROM feed_items WHERE id=?`, itemID).Scan(&brandID, &title, &existingTopic)
	if err != nil {
		return Topic{}, err
	}
	if existingTopic != "" {
		return s.GetTopic(ctx, existingTopic)
	}
	query := strings.TrimSpace(title)
	if r := []rune(query); len(r) > 120 {
		query = strings.TrimSpace(string(r[:120]))
	}
	top, err := s.CreateTopic(ctx, brandID, query, nil, now)
	if err != nil {
		return Topic{}, err
	}
	if err := s.growthUpdate(ctx, `UPDATE feed_items SET status='PROMOTED', topic_id=? WHERE id=?`, top.ID, itemID); err != nil {
		return Topic{}, err
	}
	return top, nil
}

func (s *Store) DismissFeedItem(ctx context.Context, itemID string) error {
	if !models.IsValidSafeID(itemID) {
		return errors.New("invalid feed item id")
	}
	return s.growthUpdate(ctx, `UPDATE feed_items SET status='DISMISSED' WHERE id=?`, itemID)
}
