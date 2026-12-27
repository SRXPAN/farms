package db

import "context"

// CanvasHead contains only the data used to choose and draw a HUD item.
type CanvasHead struct {
	ID, BrandID, SourceID, Status, UpdatedAt         string
	SourceTitle                                      string
	Script, Video, Cover, Publication, Account, Mode string
	Held, Voiced                                     bool
}

// Choose work in progress first, then completed renders, then drafts and
// stopped jobs. A newer held storyboard must not displace a ready video.
// The first row is the farm head. Each brand gets its own choice as well.
func (s *Store) CanvasHeads(ctx context.Context) ([]CanvasHead, error) {
	rows, err := s.reader.QueryContext(ctx, `
WITH ranked AS (
 SELECT v.id, v.brand_id, v.updated_at,
 CASE WHEN v.status='READY' AND EXISTS (
           SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.status='PUBLISHING'
      ) THEN -1
      WHEN v.status IN ('MUTATING','RENDERING','VALIDATING','RENDERED')
        OR (v.status='MUTATED' AND v.storyboard_hold=0 AND v.next_retry_at IS NULL) THEN 0
      WHEN v.status IN ('READY','REVIEW_BUFFER') THEN 1 ELSE 2 END AS priority
 FROM variants v
), latest AS (
 SELECT *, row_number() OVER (PARTITION BY brand_id ORDER BY priority,updated_at DESC,id DESC) AS position
 FROM ranked
)
SELECT v.id,v.brand_id,c.source_id,v.status,v.updated_at,v.script_json,
 coalesce(v.video_path,''),coalesce(v.cover_path,''),coalesce(p.status,''),
 coalesce(p.account_id,''),coalesce(a.publish_mode,''),v.storyboard_hold,coalesce(v.tts_duration_sec,0)>0,src.title
FROM latest l JOIN variants v ON v.id=l.id JOIN source_clips c ON c.id=v.clip_id JOIN sources src ON src.id=c.source_id
LEFT JOIN publications p ON p.id=(
 SELECT id FROM publications WHERE variant_id=v.id AND status NOT IN ('CANCELLED','SUPERSEDED')
 ORDER BY status='PUBLISHING' DESC, created_at DESC, id DESC LIMIT 1)
LEFT JOIN platform_accounts a ON a.id=p.account_id
WHERE l.position=1 ORDER BY l.priority,v.updated_at DESC,v.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var heads []CanvasHead
	for rows.Next() {
		var h CanvasHead
		if err := rows.Scan(&h.ID, &h.BrandID, &h.SourceID, &h.Status, &h.UpdatedAt, &h.Script,
			&h.Video, &h.Cover, &h.Publication, &h.Account, &h.Mode, &h.Held, &h.Voiced, &h.SourceTitle); err != nil {
			return nil, err
		}
		heads = append(heads, h)
	}
	return heads, rows.Err()
}
