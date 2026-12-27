package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TopicShot is one reusable clean 2–5 s plan cut from scouted footage (no audio).
type TopicShot struct {
	TextHint    *ShotTextHint `json:"text_hint,omitempty"`
	SharedFrom  string        `json:"-"` // validate the donor inside the same transaction as the copy
	Vision      *VisionSheet  `json:"-"`
	Number      int           `json:"-"`
	ID          string        `json:"id"`
	TopicID     string        `json:"topic_id"`
	SourceURL   string        `json:"source_url"`
	SourceTitle string        `json:"source_title"`
	Author      string        `json:"author,omitempty"` // empty = unknown
	License     string        `json:"license_terms,omitempty"`
	TakenAt     string        `json:"taken_at,omitempty"` // as the archive states it
	SHA256      string        `json:"sha256,omitempty"`
	Look        ShotLook      `json:"look"`
	FilePath    string        `json:"file_path"`
	ThumbPath   string        `json:"thumb_path"`
	DurationMs  int64         `json:"duration_ms"`
	VisualTags  []string      `json:"visual_tags"`
	IsClean     *bool         `json:"is_clean"` // nil = not tagged yet
	Manual      bool          `json:"manual"`   // verdict set by a human in the gallery
	LastUsedAt  string        `json:"last_used_at"`
	UsageCount  int           `json:"usage_count"`
	CreatedAt   string        `json:"created_at"`
	DHash       string        `json:"dhash,omitempty"`
	PHash       string        `json:"phash,omitempty"`
}

// ShotVerdict is a Vision tagging result for one shot.
type ShotVerdict struct {
	ShotID  string
	Tags    []string
	IsClean bool
	Look    ShotLook
}

// InsertTopicShots stores newly cut shots (idempotent on topic_id+file_path), skipping cross-brand perceptual duplicates.
func (s *Store) InsertTopicShots(ctx context.Context, topicID string, shots []TopicShot, now time.Time) ([]TopicShot, error) {
	return s.InsertTopicShotsWithin(ctx, topicID, shots, now, MaxShotHammingDistance)
}

// InsertTopicShotsWithin is InsertTopicShots with the duplicate threshold of the brand's Node Studio.
func (s *Store) InsertTopicShotsWithin(ctx context.Context, topicID string, shots []TopicShot, now time.Time, maxDist int) ([]TopicShot, error) {
	ts := FormatTime(now)
	var out []TopicShot
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		existingHashes, err := queryAllShotHashes(ctx, conn)
		if err != nil {
			return err
		}
		existingIDs := make(map[string]struct{}, len(existingHashes))
		for _, e := range existingHashes {
			existingIDs[e.ShotID] = struct{}{}
		}
		out = make([]TopicShot, 0, len(shots))
		for _, sh := range shots {
			if sh.SharedFrom != "" {
				var origin string
				if err := conn.QueryRowContext(ctx, `SELECT coalesce(text_hint_json,''),author,license_terms,taken_at,sha256 FROM topic_shots
 WHERE id=? AND file_path=? AND thumb_path=? AND is_clean=1`, sh.SharedFrom, sh.FilePath, sh.ThumbPath).Scan(&origin, &sh.Author, &sh.License, &sh.TakenAt, &sh.SHA256); err != nil {
					return fmt.Errorf("джерело шоту %s недоступне: %w", sh.SharedFrom, err)
				}
				sh.TextHint = scanShotHint(origin)
			}
			if err := ownFootage(ctx, conn, topicID, sh.SourceURL); err != nil {
				return err
			}
			sh.TopicID = topicID
			sh.ID = "shot_" + shortHashHex(topicID+":"+sh.FilePath, 12)
			sh.CreatedAt = ts
			sh.DHash = NormalizeHashHex(sh.DHash)
			sh.PHash = NormalizeHashHex(sh.PHash)
			sh.Author, sh.License, sh.TakenAt = cleanCredit(sh.Author), cleanCredit(sh.License), cleanCredit(sh.TakenAt)
			if _, known := existingIDs[sh.ID]; !known {
				if _, dup := IsPerceptualDuplicate(sh.DHash, sh.PHash, existingHashes, maxDist); dup {
					continue
				}
			}
			res, err := conn.ExecContext(ctx, `
INSERT INTO topic_shots(id, topic_id, source_url, source_title, file_path, thumb_path, duration_ms, created_at, source_key, dhash, phash, text_hint_json, author, license_terms, taken_at, sha256)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(topic_id, file_path) DO NOTHING`, sh.ID, topicID, sh.SourceURL, sh.SourceTitle, sh.FilePath, sh.ThumbPath, sh.DurationMs, ts, footageKey(sh.SourceURL), sh.DHash, sh.PHash, sh.TextHint.encoded(), sh.Author, sh.License, sh.TakenAt, sh.SHA256)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 && (sh.DHash != "" || sh.PHash != "") {
				existingHashes = append(existingHashes, ShotHashPair{
					ShotID:  sh.ID,
					TopicID: topicID,
					DHash:   sh.DHash,
					PHash:   sh.PHash,
				})
				existingIDs[sh.ID] = struct{}{}
			}
			if sh.Vision != nil {
				paths, _ := json.Marshal(sh.Vision.Paths)
				if _, err := conn.ExecContext(ctx, `INSERT INTO vision_queue(shot_id,shot_number,first_number,sheet_size,paths_json)
     SELECT id,?,?,?,? FROM topic_shots WHERE id=? AND is_clean IS NULL ON CONFLICT(shot_id) DO NOTHING`,
					sh.Number, sh.Vision.FirstN, sh.Vision.Count, string(paths), sh.ID); err != nil {
					return err
				}
			}
			out = append(out, sh)
		}
		return nil
	})
	return out, err
}

const shotSelect = `
SELECT id, topic_id, source_url, source_title, file_path, thumb_path, duration_ms, visual_tags, is_clean, manual,
       COALESCE(last_used_at, ''), usage_count, created_at, dhash, phash, coalesce(text_hint_json,''), author, license_terms, taken_at, sha256, look
FROM topic_shots`

func scanShot(r rowScanner) (TopicShot, error) {
	var sh TopicShot
	var tags, hint, look string
	var clean sql.NullInt64
	var manual int
	err := r.Scan(&sh.ID, &sh.TopicID, &sh.SourceURL, &sh.SourceTitle, &sh.FilePath, &sh.ThumbPath, &sh.DurationMs,
		&tags, &clean, &manual, &sh.LastUsedAt, &sh.UsageCount, &sh.CreatedAt, &sh.DHash, &sh.PHash, &hint, &sh.Author, &sh.License, &sh.TakenAt, &sh.SHA256, &look)
	if err != nil {
		return sh, err
	}
	sh.TextHint = scanShotHint(hint)
	_ = json.Unmarshal([]byte(tags), &sh.VisualTags)
	_ = json.Unmarshal([]byte(look), &sh.Look)
	if clean.Valid {
		v := clean.Int64 == 1
		sh.IsClean = &v
	}
	sh.Manual = manual == 1
	return sh, nil
}

func (s *Store) queryShots(ctx context.Context, where string, args ...any) ([]TopicShot, error) {
	rows, err := s.reader.QueryContext(ctx, shotSelect+" "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TopicShot
	for rows.Next() {
		sh, sErr := scanShot(rows)
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// ListTopicShots returns every shot of a topic in cut order.
func (s *Store) ListTopicShots(ctx context.Context, topicID string) ([]TopicShot, error) {
	return s.queryShots(ctx, "WHERE topic_id = ? ORDER BY created_at ASC, file_path ASC", topicID)
}

// ListCleanTopicShots returns shots usable in storyboards: clean, least used first.
func (s *Store) ListCleanTopicShots(ctx context.Context, topicID string) ([]TopicShot, error) {
	return s.EditorialShots(ctx, topicID, "")
}

// EditorialShots includes a variant's own slots when reopening or rendering it.
func (s *Store) EditorialShots(ctx context.Context, topic, variant string) ([]TopicShot, error) {
	return s.queryShots(ctx, `WHERE topic_id = ? AND id IN (
  SELECT id FROM editorial_pool ep WHERE ep.topic_id=? AND (uses<3 OR EXISTS (
   SELECT 1 FROM shot_slots r WHERE r.shot_id=ep.id AND r.variant_id=?)))
 ORDER BY (SELECT uses FROM editorial_pool ep WHERE ep.id=topic_shots.id),last_used_at,file_path`, topic, topic, variant)
}

// GetTopicShot returns one shot.
func (s *Store) GetTopicShot(ctx context.Context, id string) (TopicShot, error) {
	sh, err := scanShot(s.reader.QueryRowContext(ctx, shotSelect+" WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return sh, fmt.Errorf("шот %s не знайдено", id)
	}
	return sh, err
}

// ApplyShotVerdicts stores Vision tags; shots with a manual (human) verdict keep that verdict.
func (s *Store) ApplyShotVerdicts(ctx context.Context, verdicts []ShotVerdict) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, v := range verdicts {
			if _, err := conn.ExecContext(ctx, "DELETE FROM vision_queue WHERE shot_id=?", v.ShotID); err != nil {
				return err
			}
			tags, _ := json.Marshal(v.Tags)
			clean := 0
			if v.IsClean {
				clean = 1
			}
			if _, err := conn.ExecContext(ctx, `
UPDATE topic_shots SET visual_tags = ?, look = ?, is_clean = CASE WHEN manual = 1 THEN is_clean ELSE ? END WHERE id = ?`,
				string(tags), v.Look.encoded(), clean, v.ShotID); err != nil {
				return err
			}
		}
		return nil
	})
}

// MarkTopicShot sets a human verdict (good/bad) that Vision re-tagging never overrides.
func (s *Store) MarkTopicShot(ctx context.Context, id string, clean bool) error {
	return s.WithWriteTx(ctx, func(conn *sql.Conn) error { return markShot(ctx, conn, id, clean) })
}

func markShot(ctx context.Context, conn *sql.Conn, id string, clean bool) error {
	v := 0
	if clean {
		v = 1
	}
	if _, err := conn.ExecContext(ctx, "DELETE FROM vision_queue WHERE shot_id=?", id); err != nil {
		return err
	}
	res, err := conn.ExecContext(ctx, "UPDATE topic_shots SET is_clean = ?, manual = 1, pin_hook=pin_hook*? WHERE id = ?", v, v, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("шот %s не знайдено", id)
	}
	return nil
}

// DeleteTopicShot removes only the requested row. Physical files may be shared
// by other topics. The caller must filter the candidates after this commit.
func (s *Store) DeleteTopicShot(ctx context.Context, id string) (TopicShot, error) {
	var sh TopicShot
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) (err error) {
		sh, err = deleteShot(ctx, conn, id)
		return err
	})
	return sh, err
}

func deleteShot(ctx context.Context, conn *sql.Conn, id string) (TopicShot, error) {
	sh, err := scanShot(conn.QueryRowContext(ctx, shotSelect+" WHERE id=?", id))
	if err != nil {
		return sh, err
	}
	// Also guard pre-reservation scripts left by earlier builds.
	var busy int
	err = conn.QueryRowContext(ctx, `SELECT EXISTS(
 SELECT 1 FROM variants v WHERE v.recipe_id='topic_autopilot'
 AND v.status IN ('MUTATED','RENDERING','RENDERED','VALIDATING')
 AND (EXISTS(SELECT 1 FROM shot_slots ss WHERE ss.shot_id=? AND ss.variant_id=v.id)
      OR EXISTS(SELECT 1 FROM json_each(CASE WHEN json_valid(v.script_json) THEN v.script_json END,'$.shot_ids')
		WHERE value=?)))`, id, id).Scan(&busy)
	if err != nil {
		return sh, err
	}
	if busy != 0 {
		return sh, ErrShotInUse
	}
	res, err := conn.ExecContext(ctx, "DELETE FROM topic_shots WHERE id=?", id)
	return sh, affected(res, err, "шот уже змінено")
}

var ErrShotInUse = errors.New("цей шот потрібен чернетці або монтажу")

// VisitShotPaths streams references once per cleanup batch, including rejected shots.
func (s *Store) VisitShotPaths(ctx context.Context, visit func(video, thumb string)) error {
	rows, err := s.reader.QueryContext(ctx, "SELECT file_path, thumb_path FROM topic_shots")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var file, thumb string
		if err := rows.Scan(&file, &thumb); err != nil {
			return err
		}
		visit(file, thumb)
	}
	return rows.Err()
}

// A failed shot update must also roll back RENDERED and the edit manifest.
func touchTopicShots(ctx context.Context, c *sql.Conn, brand, variant string, ids []string, now time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	var topic string
	if err := c.QueryRowContext(ctx, `SELECT t.id FROM topics t JOIN source_clips cl ON cl.source_id='src_'||t.id
 JOIN variants v ON v.clip_id=cl.id WHERE t.brand_id=? AND v.id=?`, brand, variant).Scan(&topic); err != nil {
		return err
	}
	if err := reserveShots(ctx, c, topic, variant, ids); err != nil {
		return err
	}
	for _, id := range ids {
		if id == "" {
			continue
		}
		// Count each variant once, even after an edit or a second render.
		res, err := c.ExecContext(ctx, "UPDATE shot_slots SET rendered=1 WHERE shot_id=? AND variant_id=? AND rendered=0", id, variant)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			continue
		}
		var updated string
		err = c.QueryRowContext(ctx, `UPDATE topic_shots SET usage_count=usage_count+1,last_used_at=?
   WHERE id=? AND is_clean=1 RETURNING id`, FormatTime(now), id).Scan(&updated)
		if err != nil {
			return fmt.Errorf("не вдалося зафіксувати шот %s: %w", id, err)
		}
	}
	return nil
}

func reserveShots(ctx context.Context, c *sql.Conn, topic, variant string, ids []string) error {
	if _, err := c.ExecContext(ctx, "DELETE FROM shot_slots WHERE variant_id=? AND rendered=0", variant); err != nil {
		return err
	}
	for _, id := range ids {
		if id == "" { // a scene that is drawn has no footage
			continue
		}
		var found string
		if err := c.QueryRowContext(ctx, `SELECT id FROM editorial_pool e WHERE topic_id=? AND id=? AND (uses<3 OR EXISTS(
   SELECT 1 FROM shot_slots r WHERE r.shot_id=e.id AND r.variant_id=?))`, topic, id, variant).Scan(&found); err != nil {
			return fmt.Errorf("шот %s недоступний для цього варіанта: %w", id, err)
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO shot_slots(shot_id,variant_id) VALUES(?,?) ON CONFLICT DO NOTHING", id, variant); err != nil {
			return err
		}
	}
	return nil
}
