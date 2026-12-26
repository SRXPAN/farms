package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// sameTopic compares names the way a person does: letter case and extra spaces mean nothing.
func sameTopic(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// EnsureTopic returns the topic of the brand with this name and adds it when there is none, so a
// name typed twice never makes two cards.
func (s *Store) EnsureTopic(ctx context.Context, brandID, query string, modifiers []string, now time.Time) (t Topic, created bool, err error) {
	list, err := s.ListTopics(ctx)
	if err != nil {
		return Topic{}, false, err
	}
	for _, t := range list {
		if t.BrandID == brandID && sameTopic(t.Query, query) {
			return t, false, nil
		}
	}
	t, err = s.CreateTopic(ctx, brandID, strings.Join(strings.Fields(query), " "), modifiers, now)
	return t, err == nil, err
}

// freeTopicID gives a topic another ID when the usual one belongs to a topic that was renamed since.
func freeTopicID(ctx context.Context, c *sql.Conn, t *Topic) error {
	var name string
	err := c.QueryRowContext(ctx, "SELECT query FROM topics WHERE id=?", t.ID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err == nil && !sameTopic(name, t.Query) {
		t.ID = "top_" + shortHashHex(t.BrandID+":"+strings.ToLower(t.Query)+":"+t.CreatedAt, 12)
	}
	return err
}
