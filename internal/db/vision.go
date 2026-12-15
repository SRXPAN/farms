package db

import (
	"context"
	"encoding/json"
)

// All three stills share the same numbering. Numbers can repeat in later batches.
type VisionSheet struct {
	Paths  []string       `json:"paths"`
	FirstN int            `json:"first_n"`
	Count  int            `json:"count"`
	IDs    map[int]string `json:"-"`
}

func (s *Store) PendingVision(ctx context.Context, topic string) ([]VisionSheet, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT q.paths_json,q.first_number,q.sheet_size,q.shot_number,q.shot_id
 FROM vision_queue q JOIN topic_shots sh ON sh.id=q.shot_id
 WHERE sh.topic_id=? AND sh.is_clean IS NULL AND sh.manual=0 ORDER BY q.paths_json,q.shot_number`, topic)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VisionSheet
	var prev string
	for rows.Next() {
		var raw, id string
		var first, count, n int
		if err := rows.Scan(&raw, &first, &count, &n, &id); err != nil {
			return nil, err
		}
		if raw != prev {
			sheet := VisionSheet{FirstN: first, Count: count, IDs: map[int]string{}}
			if err := json.Unmarshal([]byte(raw), &sheet.Paths); err != nil {
				return nil, err
			}
			out = append(out, sheet)
			prev = raw
		}
		out[len(out)-1].IDs[n] = id
	}
	return out, rows.Err()
}
