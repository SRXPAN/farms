package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ArticleFact stores sanitized primary-source facts extracted from a feed item's linked article.
type ArticleFact struct {
	FeedItemID    string `json:"feed_item_id"`
	SourceURL     string `json:"source_url"`
	Domain        string `json:"domain"`
	Title         string `json:"title"`
	Author        string `json:"author"`
	PublishedDate string `json:"published_date"`
	ExtractedText string `json:"extracted_text"`
	HeadlineOnly  bool   `json:"headline_only"`
	ExtractedAt   string `json:"extracted_at"`
}

// UpsertArticleFact inserts or updates sanitized article facts for one feed item.
func (s *Store) UpsertArticleFact(ctx context.Context, fact ArticleFact, now time.Time) error {
	feedItemID := strings.TrimSpace(fact.FeedItemID)
	sourceURL := strings.TrimSpace(fact.SourceURL)
	domain := strings.ToLower(strings.TrimSpace(fact.Domain))
	if feedItemID == "" {
		return errors.New("feed_item_id is required")
	}
	if sourceURL == "" {
		return errors.New("source_url is required")
	}
	if domain == "" {
		return errors.New("domain is required")
	}
	headlineOnly := 0
	if fact.HeadlineOnly || strings.TrimSpace(fact.ExtractedText) == "" {
		headlineOnly = 1
	}
	extractedAt := strings.TrimSpace(fact.ExtractedAt)
	if extractedAt == "" {
		extractedAt = FormatTime(now)
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `
INSERT INTO feed_article_facts(
	feed_item_id, source_url, domain, title, author, published_date, extracted_text, headline_only, extracted_at
) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(feed_item_id) DO UPDATE SET
	source_url=excluded.source_url,
	domain=excluded.domain,
	title=excluded.title,
	author=excluded.author,
	published_date=excluded.published_date,
	extracted_text=excluded.extracted_text,
	headline_only=excluded.headline_only,
	extracted_at=excluded.extracted_at`,
			feedItemID,
			sourceURL,
			domain,
			strings.TrimSpace(fact.Title),
			strings.TrimSpace(fact.Author),
			strings.TrimSpace(fact.PublishedDate),
			strings.TrimSpace(fact.ExtractedText),
			headlineOnly,
			extractedAt,
		)
		return err
	})
}

// GetArticleFact loads the extracted article fact row for a single feed item.
func (s *Store) GetArticleFact(ctx context.Context, feedItemID string) (ArticleFact, error) {
	var f ArticleFact
	var headlineOnly int
	err := s.reader.QueryRowContext(ctx, `
SELECT feed_item_id, source_url, domain, title, author, published_date, extracted_text, headline_only, extracted_at
FROM feed_article_facts
WHERE feed_item_id=?`, strings.TrimSpace(feedItemID)).Scan(
		&f.FeedItemID,
		&f.SourceURL,
		&f.Domain,
		&f.Title,
		&f.Author,
		&f.PublishedDate,
		&f.ExtractedText,
		&headlineOnly,
		&f.ExtractedAt,
	)
	if err != nil {
		return ArticleFact{}, err
	}
	f.HeadlineOnly = headlineOnly == 1
	return f, nil
}

// GetArticleFactByTopic returns the most recent sanitized article fact linked to a promoted topic.
// Returns (nil, nil) when the topic has no feed article fact yet.
func (s *Store) GetArticleFactByTopic(ctx context.Context, topicID string) (*ArticleFact, error) {
	var f ArticleFact
	var headlineOnly int
	err := s.reader.QueryRowContext(ctx, `
SELECT f.feed_item_id, f.source_url, f.domain, f.title, f.author, f.published_date, f.extracted_text, f.headline_only, f.extracted_at
FROM feed_article_facts f
JOIN feed_items i ON i.id=f.feed_item_id
WHERE i.topic_id=?
ORDER BY f.extracted_at DESC
LIMIT 1`, strings.TrimSpace(topicID)).Scan(
		&f.FeedItemID,
		&f.SourceURL,
		&f.Domain,
		&f.Title,
		&f.Author,
		&f.PublishedDate,
		&f.ExtractedText,
		&headlineOnly,
		&f.ExtractedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.HeadlineOnly = headlineOnly == 1
	return &f, nil
}

// ListArticleFactsByDomain returns recent extracted article facts for one domain.
func (s *Store) ListArticleFactsByDomain(ctx context.Context, domain string, limit int) ([]ArticleFact, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.reader.QueryContext(ctx, `
SELECT feed_item_id, source_url, domain, title, author, published_date, extracted_text, headline_only, extracted_at
FROM feed_article_facts
WHERE domain=?
ORDER BY extracted_at DESC, feed_item_id ASC
LIMIT ?`, strings.ToLower(strings.TrimSpace(domain)), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []ArticleFact{}
	for rows.Next() {
		var f ArticleFact
		var headlineOnly int
		if err := rows.Scan(
			&f.FeedItemID,
			&f.SourceURL,
			&f.Domain,
			&f.Title,
			&f.Author,
			&f.PublishedDate,
			&f.ExtractedText,
			&headlineOnly,
			&f.ExtractedAt,
		); err != nil {
			return nil, err
		}
		f.HeadlineOnly = headlineOnly == 1
		out = append(out, f)
	}
	return out, rows.Err()
}
