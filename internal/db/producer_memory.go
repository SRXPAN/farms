package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"
)

var ErrMemoryConflict = errors.New("Нотатки вже змінено. Відкрийте пам’ять бренду ще раз.")

type ProducerNote struct {
	TopicID  string   `json:"topic_id"`
	Revision int64    `json:"revision"`
	Rubric   string   `json:"rubric"`
	Series   string   `json:"series"`
	Promise  string   `json:"promise"`
	Rejected []string `json:"rejected"`
}

type TopicMemory struct {
	ProducerNote
	Query   string `json:"query"`
	Last    string `json:"last"`
	LastURL string `json:"last_url"`
	LastAt  string `json:"last_at"`
}

// Only public releases can be the last episode. Other angles still count for deduplication.
const seriesTopics = `WITH members AS (
 SELECT t.id,t.query,coalesce(nullif(n.series_key,''),'topic:'||t.id) grp
 FROM topics t LEFT JOIN producer_memory n ON n.topic_id=t.id WHERE t.brand_id=?1
)`

func topicMemories(ctx context.Context, q sqlQueryer, brand, topic string) ([]TopicMemory, error) {
	rows, err := q.QueryContext(ctx, seriesTopics+`, releases AS (
 SELECT m.grp,a.angle_title,p.published_at,p.post_url,
 row_number() OVER(PARTITION BY m.grp ORDER BY p.published_at DESC,p.id DESC,a.used_at DESC,a.id DESC) pos
 FROM members m JOIN topic_angles a ON a.topic_id=m.id
 JOIN variants v ON v.id=a.variant_id AND v.brand_id=?1
 JOIN publications p ON p.variant_id=v.id AND p.status='PUBLISHED' AND p.studio_visibility='public'
 WHERE p.published_at IS NOT NULL AND (?2='' OR m.grp=(SELECT grp FROM members WHERE id=?2))
)
 SELECT m.id,m.query,coalesce(n.revision,0),coalesce(n.rubric,''),coalesce(n.series,''),coalesce(n.promise,''),
 coalesce(n.rejected,'[]'),coalesce(r.angle_title,''),coalesce(r.post_url,''),coalesce(r.published_at,'')
 FROM members m LEFT JOIN producer_memory n ON n.topic_id=m.id LEFT JOIN releases r ON r.grp=m.grp AND r.pos=1
 WHERE ?2='' OR m.id=?2 ORDER BY m.query,m.id`, brand, topic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TopicMemory{}
	for rows.Next() {
		var note TopicMemory
		var raw string
		if err = rows.Scan(&note.TopicID, &note.Query, &note.Revision, &note.Rubric, &note.Series, &note.Promise, &raw, &note.Last, &note.LastURL, &note.LastAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &note.Rejected); err != nil {
			return nil, err
		}
		out = append(out, note)
	}
	return out, rows.Err()
}

func (s *Store) ProducerMemory(ctx context.Context, brand string) ([]TopicMemory, error) {
	return topicMemories(ctx, s.reader, brand, "")
}

func (s *Store) SaveProducerNote(ctx context.Context, brand string, n ProducerNote) error {
	clean := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	n.Rubric, n.Series, n.Promise = clean(n.Rubric), clean(n.Series), clean(n.Promise)
	if n.TopicID == "" || utf8.RuneCountInString(n.Rubric) > 80 || utf8.RuneCountInString(n.Series) > 80 ||
		utf8.RuneCountInString(n.Promise) > 300 || len(n.Rejected) > 30 {
		return errors.New("Перевірте довжину нотаток і кількість відхилених ракурсів.")
	}
	seen := map[string]bool{}
	rejected := []string{}
	for _, v := range n.Rejected {
		v = clean(v)
		key := strings.ToLower(v)
		if v == "" || utf8.RuneCountInString(v) > 160 || seen[key] {
			return errors.New("Кожен відхилений ракурс має бути унікальним, до 160 символів.")
		}
		seen[key] = true
		rejected = append(rejected, v)
	}
	raw, err := json.Marshal(rejected)
	if err != nil {
		return err
	}
	key := ""
	if n.Series != "" {
		key = "series:" + strings.ToLower(n.Series)
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var version int64
		err := c.QueryRowContext(ctx, `SELECT coalesce(m.revision,0) FROM topics t LEFT JOIN producer_memory m ON t.id=m.topic_id
 WHERE t.id=? AND t.brand_id=?`, n.TopicID, brand).Scan(&version)
		if err != nil {
			return err
		}
		if version != n.Revision {
			return ErrMemoryConflict
		}
		_, err = c.ExecContext(ctx, `INSERT INTO producer_memory(topic_id,revision,rubric,series,series_key,promise,rejected)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(topic_id) DO UPDATE SET revision=excluded.revision,rubric=excluded.rubric,
 series=excluded.series,series_key=excluded.series_key,promise=excluded.promise,rejected=excluded.rejected`,
			n.TopicID, version+1, n.Rubric, n.Series, key, n.Promise, string(raw))
		return err
	})
}

type StoryHistory struct {
	Angles []TopicAngle
	Notes  []TopicMemory
}

// StoryHistory reads the current topic and explicitly linked siblings in one snapshot.
// Keep rejected ideas out of the embedding cache and published episode count.
func (s *Store) StoryHistory(ctx context.Context, brand, topic string) (StoryHistory, error) {
	var h StoryHistory
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return h, err
	}
	defer tx.Rollback()
	notes, err := topicMemories(ctx, tx, brand, topic)
	if err != nil {
		return h, err
	}
	if len(notes) == 0 {
		return h, sql.ErrNoRows
	}
	h.Notes = notes
	rows, err := tx.QueryContext(ctx, seriesTopics+` SELECT a.id,a.topic_id,a.angle_title,a.hook_summary,coalesce(a.variant_id,''),a.used_at
 FROM members m JOIN topic_angles a ON a.topic_id=m.id WHERE m.grp=(SELECT grp FROM members WHERE id=?2)
 ORDER BY a.used_at,a.id`, brand, topic)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		var a TopicAngle
		if err = rows.Scan(&a.ID, &a.TopicID, &a.AngleTitle, &a.HookSummary, &a.VariantID, &a.UsedAt); err != nil {
			return h, err
		}
		h.Angles = append(h.Angles, a)
	}
	if err = rows.Err(); err != nil {
		return h, err
	}
	if notes[0].Series == "" {
		return h, nil
	}
	rows, err = tx.QueryContext(ctx, seriesTopics+` SELECT n.promise,n.rejected FROM members m JOIN producer_memory n ON n.topic_id=m.id
 WHERE m.grp=(SELECT grp FROM members WHERE id=?2) AND m.id!=?2 ORDER BY m.id`, brand, topic)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		var n TopicMemory
		var raw string
		if err = rows.Scan(&n.Promise, &raw); err != nil {
			return h, err
		}
		if err = json.Unmarshal([]byte(raw), &n.Rejected); err != nil {
			return h, err
		}
		h.Notes = append(h.Notes, n)
	}
	return h, rows.Err()
}
