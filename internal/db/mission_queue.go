package db

import (
	"context"
	"errors"
)

// VariantPrioritySQL is the queue priority of a video (alias v): its most urgent destination that
// is not banned, P4 when it has none. Production queues order by it, then FIFO.
const VariantPrioritySQL = `coalesce((SELECT min(qa.priority) FROM eligible_variant_accounts qe
 JOIN platform_accounts qa ON qa.id=qe.account_id WHERE qe.variant_id=v.id AND qa.account_status!='BANNED'), 4)`

// SourcePrioritySQL is the queue priority of a donor source (alias s): its most urgent active target
// brand priority, or P3 when none is linked yet.
const SourcePrioritySQL = `coalesce((SELECT min(pa.priority) FROM subscribed_sources ss
 JOIN platform_accounts pa ON pa.brand_id=ss.brand_id
 JOIN brands br ON br.id=ss.brand_id
 WHERE ss.source_id=s.id AND br.status='ACTIVE' AND pa.account_status!='BANNED'), 3)`

// QueueItem is one job waiting for the PC: a donor source, a video in production, or a publication.
type QueueItem struct {
	Kind      string `json:"kind"` // source | video | publication
	ID        string `json:"id"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	BrandID   string `json:"brand_id"`
	BrandName string `json:"brand_name"`
	ChannelID string `json:"channel_id"` // publications only
	Handle    string `json:"handle"`
	Platform  string `json:"platform"`
	Priority  int    `json:"priority"`
	Mission   string `json:"mission"`
	At        string `json:"at"` // scheduled_at for publications, created_at for sources/videos
}

// QueueSnapshot is the live queue in processing order with counts per priority and stage breakdown.
type QueueSnapshot struct {
	Items       []QueueItem    `json:"items"`
	Counts      map[string]int `json:"counts"`       // "P1".."P4"
	Breakdown   map[string]int `json:"breakdown"`    // "sources", "produce", "publish"
	ReviewCount int            `json:"review_count"` // awaiting human review (separate from Total)
	Total       int            `json:"total"`
}

const queueSQL = `
SELECT * FROM (
 SELECT 'source' kind, s.id, s.title, s.status,
  coalesce((SELECT br.id FROM subscribed_sources ss JOIN brands br ON br.id=ss.brand_id WHERE ss.source_id=s.id ORDER BY br.id LIMIT 1), '') brand_id,
  coalesce((SELECT br.name FROM subscribed_sources ss JOIN brands br ON br.id=ss.brand_id WHERE ss.source_id=s.id ORDER BY br.id LIMIT 1), '') brand_name,
  '' channel, '' handle, s.origin_platform platform, ` + SourcePrioritySQL + ` prio, '' mission, s.created_at at
 FROM sources s
 WHERE s.origin_platform != '` + TopicOrigin + `' AND s.status IN ('PENDING','QUEUED','DOWNLOADING','RETRY_WAIT')
 UNION ALL
 SELECT 'video', v.id, CASE WHEN json_valid(v.script_json) THEN coalesce(json_extract(v.script_json,'$.angle_title'), json_extract(v.script_json,'$.title'), '') ELSE '' END,
  v.status, b.id, b.name, '' channel, '' handle, '' platform, ` + VariantPrioritySQL + ` prio, '' mission, v.created_at at
 FROM variants v JOIN brands b ON b.id=v.brand_id
 WHERE v.status IN ('PENDING','MUTATING','MUTATED','RENDERING','RENDERED','VALIDATING') AND v.storyboard_hold=0
 UNION ALL
 SELECT 'publication', p.id, CASE WHEN json_valid(v.script_json) THEN coalesce(json_extract(v.script_json,'$.angle_title'), json_extract(v.script_json,'$.title'), '') ELSE '' END,
  p.status, b.id, b.name, a.id, a.handle, a.platform, a.priority, a.mission, p.scheduled_at
 FROM publications p JOIN platform_accounts a ON a.id=p.account_id JOIN variants v ON v.id=p.variant_id
 JOIN brands b ON b.id=a.brand_id
 WHERE p.status IN ('SCHEDULED','PUBLISHING') AND a.account_status!='BANNED'
) ORDER BY prio ASC, at ASC, id ASC`

const reviewCountSQL = `SELECT
 (SELECT count(*) FROM variants v WHERE v.status='REVIEW_BUFFER' OR v.storyboard_hold=1) +
 (SELECT count(*) FROM publications p WHERE p.status IN ('ACTION_REQUIRED','NEEDS_HUMAN','EXPORTED'))`

// PriorityQueue returns the first limit jobs in the order the queues take them (P1 first, FIFO
// inside a priority), priority totals, stage breakdown, and the separate review count.
func (s *Store) PriorityQueue(ctx context.Context, limit int) (QueueSnapshot, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	snap := QueueSnapshot{
		Items:     []QueueItem{},
		Counts:    map[string]int{"P1": 0, "P2": 0, "P3": 0, "P4": 0},
		Breakdown: map[string]int{"sources": 0, "produce": 0, "publish": 0},
	}
	rows, err := s.reader.QueryContext(ctx, queueSQL)
	if err != nil {
		return snap, err
	}
	defer rows.Close()
	for rows.Next() {
		var it QueueItem
		if err := rows.Scan(&it.Kind, &it.ID, &it.Title, &it.Status, &it.BrandID, &it.BrandName, &it.ChannelID, &it.Handle,
			&it.Platform, &it.Priority, &it.Mission, &it.At); err != nil {
			return snap, err
		}
		if it.Priority < 1 || it.Priority > 4 {
			return snap, errors.New("пріоритет поза межами P1–P4")
		}
		snap.Counts["P"+string(rune('0'+it.Priority))]++
		switch it.Kind {
		case "source":
			snap.Breakdown["sources"]++
		case "video":
			snap.Breakdown["produce"]++
		case "publication":
			snap.Breakdown["publish"]++
		}
		snap.Total++
		if len(snap.Items) < limit {
			snap.Items = append(snap.Items, it)
		}
	}
	if err := rows.Err(); err != nil {
		return snap, err
	}
	if err := s.reader.QueryRowContext(ctx, reviewCountSQL).Scan(&snap.ReviewCount); err != nil {
		return snap, err
	}
	return snap, nil
}
