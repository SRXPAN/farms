package db

import "context"

// ShotHashRow is one perceptual fingerprint with the order in which the scout met it.
type ShotHashRow struct {
	ID, TopicID, DHash, PHash, CreatedAt string
}

// ShotHashIndex lists every hashed shot of the farm, oldest first. The scout compares a new shot
// with all of them, so the studio measures each shot against those that came before it.
func (s *Store) ShotHashIndex(ctx context.Context) ([]ShotHashRow, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id, topic_id, dhash, phash, created_at FROM topic_shots
 WHERE dhash != '' OR phash != '' ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ShotHashRow
	for rows.Next() {
		var r ShotHashRow
		if err := rows.Scan(&r.ID, &r.TopicID, &r.DHash, &r.PHash, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StudioVariants filters by brand before limiting. Large, busy brands cannot hide a smaller one.
func (s *Store) StudioVariants(ctx context.Context, brandID string) ([]VariantView, error) {
	return s.StudioPage(ctx, brandID, "", "", 300)
}

// StudioPage keeps studio access independent of the gallery's 300-row limit. The cursor is
// the last row already visited. SQL selects one brand before any disk checks are made.
func (s *Store) StudioPage(ctx context.Context, brand, before, lastID string, limit int) ([]VariantView, error) {
	rows, err := s.reader.QueryContext(ctx, variantViewQ+`
 WHERE v.brand_id=? AND (?='' OR (v.updated_at,v.id)<(?,?))
 ORDER BY v.updated_at DESC, v.id DESC LIMIT ?`, brand, before, before, lastID, clampLimit(limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []VariantView
	for rows.Next() {
		v, err := scanVariantView(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}

// StudioFeedCounts includes dismissed and promoted discoveries, independently of the preview limit.
func (s *Store) StudioFeedCounts(ctx context.Context, brandID, since string) (map[string][2]int, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT feed_id, count(*), sum(created_at>=?)
 FROM feed_items WHERE brand_id=? GROUP BY feed_id`, since, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string][2]int{}
	for rows.Next() {
		var id string
		var total, today int
		if err := rows.Scan(&id, &total, &today); err != nil {
			return nil, err
		}
		counts[id] = [2]int{total, today}
	}
	return counts, rows.Err()
}
