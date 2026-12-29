package db

import "context"

// PastWork is an earlier video of a brand as it was stored: nothing of it is repaired or guessed.
type PastWork struct {
	ID       string
	Script   string
	Manifest string
}

// BrandWorks lists the videos the same brand has made before this one, the newest first. A video that failed, one
// that was never put together and a translated copy of the same story are not its history.
func (s *Store) BrandWorks(ctx context.Context, id string, limit int) ([]PastWork, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT v.id,v.script_json,v.render_manifest FROM variants n JOIN variants v ON v.brand_id=n.brand_id
 WHERE n.id=?1 AND (v.created_at,v.id)<(n.created_at,n.id) AND v.status IN ('RENDERED','VALIDATING','REVIEW_BUFFER','READY') AND v.qc_status<>'FAILED'
 AND NOT EXISTS(SELECT 1 FROM variant_replications r WHERE (r.source_variant_id,r.target_variant_id) IN ((v.id,n.id),(n.id,v.id)))
 ORDER BY v.created_at DESC,v.id DESC LIMIT ?2`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PastWork
	for rows.Next() {
		var w PastWork
		if err := rows.Scan(&w.ID, &w.Script, &w.Manifest); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}
