package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// ResearchState is deliberately separate from the immutable evidence of a finished video.
type ResearchState struct {
	Revision              int64
	Settings, Key, Report string
}

var ErrResearchChanged = errors.New("джерела змінилися, оновіть дослідження")

func (s *Store) ResearchState(ctx context.Context, id string) (r ResearchState, err error) {
	err = s.reader.QueryRowContext(ctx, "SELECT revision,settings,cache_key,report FROM topic_research WHERE topic_id=?", id).Scan(&r.Revision, &r.Settings, &r.Key, &r.Report)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return
}

func (s *Store) SaveResearch(ctx context.Context, id string, r ResearchState) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var q sql.Result
		var err error
		if r.Revision == 0 {
			q, err = c.ExecContext(ctx, "INSERT INTO topic_research(topic_id,revision,settings,cache_key,report) VALUES(?,1,?,?,?) ON CONFLICT DO NOTHING", id, r.Settings, r.Key, r.Report)
		} else {
			q, err = c.ExecContext(ctx, "UPDATE topic_research SET revision=revision+1,settings=?,cache_key=?,report=? WHERE topic_id=? AND revision=?", r.Settings, r.Key, r.Report, id, r.Revision)
		}
		if err != nil {
			return err
		}
		if n, err := q.RowsAffected(); err != nil || n != 1 {
			return ErrResearchChanged
		}
		return nil
	})
}

// DropResearch returns a topic to the route without checked sources. Finished evidence stays with its videos.
func (s *Store) DropResearch(ctx context.Context, id string, revision int64) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, "DELETE FROM topic_research WHERE topic_id=? AND revision=?", id, revision)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrResearchChanged
		}
		return nil
	})
}

// ResearchArchive only reads active subscriptions belonging to this brand. Match in Go for Cyrillic.
func (s *Store) ResearchArchive(ctx context.Context, brand string, terms []string) ([]ArticleFact, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT i.id,coalesce(nullif(a.source_url,''),i.url),i.title,
 coalesce(a.author,''),coalesce(nullif(a.published_date,''),i.published_at,''),CASE WHEN a.headline_only=0 THEN coalesce(a.extracted_text,'') ELSE '' END,coalesce(a.extracted_at,'')
 FROM feed_items i JOIN brand_feeds b ON b.id=i.feed_id AND b.brand_id=i.brand_id
 LEFT JOIN feed_article_facts a ON a.feed_item_id=i.id
 WHERE i.brand_id=? AND b.status='ACTIVE' AND i.status!='DISMISSED'
 ORDER BY i.created_at DESC,i.id LIMIT 500`, brand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ArticleFact
	for rows.Next() {
		var a ArticleFact
		if err := rows.Scan(&a.FeedItemID, &a.SourceURL, &a.Title, &a.Author, &a.PublishedDate, &a.ExtractedText, &a.ExtractedAt); err != nil {
			return nil, err
		}
		text := strings.ToLower(a.Title + " " + a.ExtractedText)
		for _, term := range terms {
			if strings.Contains(text, term) {
				out = append(out, a)
				break
			}
		}
		if len(out) == 24 {
			break
		}
	}
	return out, rows.Err()
}

type ResearchSnapshot struct {
	Revision int64
	Evidence json.RawMessage
}

func bindResearch(ctx context.Context, c *sql.Conn, topic, variant string, snap *ResearchSnapshot) error {
	if snap == nil {
		return nil
	}
	res, err := c.ExecContext(ctx, `INSERT INTO variant_research(variant_id,evidence)
 SELECT ?,report FROM topic_research WHERE topic_id=? AND revision=? AND report=? AND report<>''`,
		variant, topic, snap.Revision, string(snap.Evidence))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return ErrResearchChanged
	}
	return nil
}

// RebindResearch gives an unfinished script the renewed evidence of the same facts.
func (s *Store) RebindResearch(ctx context.Context, topic, variant string, old json.RawMessage, snap *ResearchSnapshot) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE variant_research SET evidence=? WHERE variant_id=? AND evidence=?
 AND EXISTS(SELECT 1 FROM topic_research WHERE topic_id=? AND revision=? AND report=?)`,
			string(snap.Evidence), variant, string(old), topic, snap.Revision, string(snap.Evidence))
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return ErrResearchChanged
		}
		// The same facts stand, so the check and the approval of this video stay with the new version.
		_, err = c.ExecContext(ctx, `INSERT INTO video_decisions(variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at)
 SELECT variant_id,video_sha256,script_sha256,?,rules,state,score,checked,report,approval,created_at FROM video_decisions
 WHERE id=(SELECT max(id) FROM video_decisions WHERE variant_id=?) AND evidence_sha256=?`,
			TextHash(string(snap.Evidence)), variant, TextHash(string(old)))
		return err
	})
}

func (s *Store) VideoResearch(ctx context.Context, id string) (json.RawMessage, error) {
	var raw string
	err := s.reader.QueryRowContext(ctx, "SELECT evidence FROM variant_research WHERE variant_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid([]byte(raw)) {
		return nil, errors.New("пошкоджено докази відео")
	}
	return json.RawMessage(raw), nil
}
