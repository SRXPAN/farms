package db

import (
	"context"
	"errors"
)

// VariantPrioritySQL is the queue priority of a video (alias v): its most urgent destination that
// is not banned, P4 when it has none. Production queues order by it, then FIFO.
const VariantPrioritySQL = `coalesce((SELECT min(qa.priority) FROM eligible_variant_accounts qe
 JOIN platform_accounts qa ON qa.id=qe.account_id WHERE qe.variant_id=v.id AND qa.account_status!='BANNED'), 4)`

// QueueItem is one job waiting for the PC: a video in production or a publication.
type QueueItem struct {
	Kind      string `json:"kind"` // video | publication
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
	At        string `json:"at"` // scheduled_at for publications, created_at for videos
}

// QueueSnapshot is the live queue in processing order with counts per priority.
type QueueSnapshot struct {
	Items  []QueueItem    `json:"items"`
	Counts map[string]int `json:"counts"` // "P1".."P4"
	Total  int            `json:"total"`
}

const queueSQL = `
SELECT * FROM (
 SELECT 'video' kind, v.id, CASE WHEN json_valid(v.script_json) THEN coalesce(json_extract(v.script_json,'$.angle_title'), json_extract(v.script_json,'$.title'), '') ELSE '' END title,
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

// PriorityQueue returns the first limit jobs in the order the queues take them (P1 first, FIFO
// inside a priority) and the size of each priority over the whole queue.
func (s *Store) PriorityQueue(ctx context.Context, limit int) (QueueSnapshot, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	snap := QueueSnapshot{Items: []QueueItem{}, Counts: map[string]int{"P1": 0, "P2": 0, "P3": 0, "P4": 0}}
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
		snap.Total++
		if len(snap.Items) < limit {
			snap.Items = append(snap.Items, it)
		}
	}
	return snap, rows.Err()
}
