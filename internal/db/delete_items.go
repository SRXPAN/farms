package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"farms/internal/models"
)

// ErrKeepHistory and ErrItemBusy separate "never" from "not now" for the UI.
var (
	ErrKeepHistory = errors.New("відео, яке опубліковано або яке могло вийти, не видаляється: на ньому тримаються перегляди, дохід і захист від повторів")
	ErrItemBusy    = errors.New("відео зараз обробляється, повторіть за хвилину")
	ErrItemMissing = errors.New("уже видалено")
)

// DeletedItems is what left the database. The caller removes the files after the commit.
type DeletedItems struct {
	Videos   []DeletedVideo
	Shots    []TopicShot
	TopicID  string
	SourceID string
}

// DeletedVideo locates the working folder and the Outbox packages of one removed video.
type DeletedVideo struct {
	ID, SourceID string
	Packages     []PublicationDetail
}

// DeleteVideo removes a video that never reached a platform, with its unsent slots. The used angle
// stays in the topic memory, and the shots it occupied become available again.
func (s *Store) DeleteVideo(ctx context.Context, id string) (DeletedItems, error) {
	var out DeletedItems
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		v, err := deleteVideo(ctx, c, id)
		out.Videos = []DeletedVideo{v}
		return err
	})
	return out, err
}

func deleteVideo(ctx context.Context, c *sql.Conn, id string) (DeletedVideo, error) {
	v := DeletedVideo{ID: id}
	if !models.IsValidSafeID(id) {
		return v, errors.New("некоректний ідентифікатор відео")
	}
	var status, clip, origin, brand string
	var claimed bool
	err := c.QueryRowContext(ctx, `SELECT v.status, coalesce(v.worker_boot_id,'')<>'', c.id, c.source_id, s.origin_platform, v.brand_id
 FROM variants v JOIN source_clips c ON c.id=v.clip_id JOIN sources s ON s.id=c.source_id WHERE v.id=?`, id).
		Scan(&status, &claimed, &clip, &v.SourceID, &origin, &brand)
	if errors.Is(err, sql.ErrNoRows) {
		return v, ErrItemMissing
	}
	if err != nil {
		return v, err
	}
	if claimed || status == "MUTATING" || status == "RENDERING" || status == "VALIDATING" {
		return v, ErrItemBusy
	}
	var sending, sent int
	// ACTION_REQUIRED and a reached commit point mean the post may already exist on the platform.
	if err := c.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE status='PUBLISHING' OR coalesce(worker_boot_id,'')<>''),
 count(*) FILTER (WHERE status IN ('PUBLISHED','DRAFT_UPLOADED','ACTION_REQUIRED') OR commit_point_reached=1
  OR coalesce(external_post_id,'')<>'' OR coalesce(post_url,'')<>''
  OR EXISTS(SELECT 1 FROM publication_metrics m WHERE m.publication_id=publications.id))
 FROM publications WHERE variant_id=?`, id).Scan(&sending, &sent); err != nil {
		return v, err
	}
	if sent > 0 {
		return v, ErrKeepHistory
	}
	if sending > 0 {
		return v, ErrItemBusy
	}
	if v.Packages, err = packagesOf(ctx, c, id); err != nil {
		return v, err
	}
	for _, q := range []string{
		// A finished render counted its shots as used. The video is gone, so the use is returned.
		`UPDATE topic_shots SET usage_count=max(0,usage_count-1) WHERE id IN (SELECT shot_id FROM shot_slots WHERE variant_id=?1 AND rendered=1)`,
		`UPDATE topic_angles SET variant_id=NULL WHERE variant_id=?1`,
		`UPDATE producer_orders SET state='cancelled',variant_id=NULL WHERE variant_id=?1`, // its day is free again
		`DELETE FROM semantic_embeddings WHERE entity_type='variant' AND entity_id=?1`,
		`DELETE FROM publication_snapshot WHERE publication_id IN (SELECT id FROM publications WHERE variant_id=?1)`,
		`UPDATE variants SET geo_source_publication=NULL WHERE geo_source_publication IN (SELECT id FROM publications WHERE variant_id=?1)`,
		`DELETE FROM publications WHERE variant_id=?1`,
		`DELETE FROM variants WHERE id=?1`,
	} {
		if _, err := c.ExecContext(ctx, q, id); err != nil {
			return v, err
		}
	}
	if origin != TopicOrigin {
		// Every pass tops up missing clip and brand pairs, so the choice of the owner is remembered.
		_, err = c.ExecContext(ctx, `INSERT INTO removed_videos(clip_id, brand_id, removed_at) VALUES(?,?,?) ON CONFLICT DO NOTHING`, clip, brand, FormatTime(time.Now()))
	} else {
		// A topic clip exists only for this video.
		_, err = c.ExecContext(ctx, `DELETE FROM source_clips WHERE id=? AND NOT EXISTS (SELECT 1 FROM variants WHERE clip_id=source_clips.id)`, clip)
	}
	return v, err
}

// RemovedVideos lists the clip and brand pairs of a source whose videos the owner deleted.
func (s *Store) RemovedVideos(ctx context.Context, sourceID string) ([][2]string, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT r.clip_id, r.brand_id FROM removed_videos r
 JOIN source_clips c ON c.id=r.clip_id WHERE c.source_id=?`, sourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var pair [2]string
		if err := rows.Scan(&pair[0], &pair[1]); err != nil {
			return nil, err
		}
		out = append(out, pair)
	}
	return out, rows.Err()
}

func packagesOf(ctx context.Context, c *sql.Conn, variant string) ([]PublicationDetail, error) {
	rows, err := c.QueryContext(ctx, `SELECT p.id, p.variant_id, p.account_id, p.scheduled_at, p.status, b.target_timezone
 FROM publications p JOIN variants v ON v.id=p.variant_id JOIN brands b ON b.id=v.brand_id WHERE p.variant_id=?`, variant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PublicationDetail
	for rows.Next() {
		var p PublicationDetail
		if err := rows.Scan(&p.ID, &p.VariantID, &p.AccountID, &p.ScheduledAt, &p.Status, &p.TargetTimezone); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteTopic removes a topic with its footage, scripts and unpublished videos, or nothing at all.
func (s *Store) DeleteTopic(ctx context.Context, id string) (DeletedItems, error) {
	out := DeletedItems{TopicID: id, SourceID: TopicSourceID(id)}
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var status string
		err := c.QueryRowContext(ctx, "SELECT status FROM topics WHERE id=?", id).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrItemMissing
		}
		if err != nil {
			return err
		}
		if out.Videos, err = deleteVideosOf(ctx, c, out.SourceID); err != nil {
			return err
		}
		rows, err := c.QueryContext(ctx, shotSelect+" WHERE topic_id=?", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			sh, err := scanShot(rows)
			if err != nil {
				return err
			}
			out.Shots = append(out.Shots, sh)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM semantic_embeddings WHERE entity_type='angle' AND entity_id IN (SELECT id FROM topic_angles WHERE topic_id=?1)`,
			`DELETE FROM semantic_embeddings WHERE entity_type='topic' AND entity_id=?1`,
			`DELETE FROM sources WHERE id='src_'||?1`,
			`UPDATE producer_orders SET state='cancelled' WHERE topic_id=?1 AND state IN ('queued','writing')`,
			`DELETE FROM topics WHERE id=?1`,
		} {
			if _, err := c.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// DeleteSource removes a donor video with its clips and the unpublished videos cut from it.
func (s *Store) DeleteSource(ctx context.Context, id string) (DeletedItems, error) {
	out := DeletedItems{SourceID: id}
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		var origin string
		var claimed bool
		err := c.QueryRowContext(ctx, `SELECT origin_platform, coalesce(worker_boot_id,'')<>''
 OR EXISTS(SELECT 1 FROM source_clips WHERE source_id=sources.id AND coalesce(worker_boot_id,'')<>'') FROM sources WHERE id=?`, id).Scan(&origin, &claimed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrItemMissing
		}
		if err != nil {
			return err
		}
		if origin == TopicOrigin {
			return errors.New("це джерело належить темі: видаліть тему")
		}
		if claimed {
			return ErrItemBusy
		}
		if out.Videos, err = deleteVideosOf(ctx, c, id); err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "DELETE FROM sources WHERE id=?", id)
		return err
	})
	return out, err
}

func deleteVideosOf(ctx context.Context, c *sql.Conn, source string) ([]DeletedVideo, error) {
	var list string
	if err := c.QueryRowContext(ctx, `SELECT coalesce(json_group_array(v.id),'[]') FROM variants v
 JOIN source_clips c ON c.id=v.clip_id WHERE c.source_id=?`, source).Scan(&list); err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal([]byte(list), &ids); err != nil {
		return nil, err
	}
	var out []DeletedVideo
	for _, id := range ids {
		v, err := deleteVideo(ctx, c, id)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}
