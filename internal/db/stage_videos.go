package db

import "context"

// StageVideo is a video whose scenes can still be shown in another way.
type StageVideo struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Held     bool   `json:"held"` // it waits for the author before the next render
	HasVideo bool   `json:"has_video"`
}

// StageVideos lists the newest videos of a brand with a text by scenes that no publication owns.
func (s *Store) StageVideos(ctx context.Context, brand string, limit int) ([]StageVideo, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT v.id,COALESCE(NULLIF(json_extract(v.script_json,'$.angle_title'),''),json_extract(v.script_json,'$.hook_text'),''),
 v.status,v.storyboard_hold,v.video_path IS NOT NULL FROM variants v
 WHERE v.brand_id=? AND v.recipe_id=? AND v.status IN ('MUTATED','REVIEW_BUFFER','READY') AND json_valid(v.script_json)
 AND COALESCE(json_extract(v.script_json,'$.genre'),'')<>'' AND NOT EXISTS(SELECT 1 FROM publications p WHERE p.variant_id=v.id AND p.status<>'SUPERSEDED')
 ORDER BY v.created_at DESC,v.id LIMIT ?`, brand, TopicRecipeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []StageVideo{}
	for rows.Next() {
		var v StageVideo
		if err := rows.Scan(&v.ID, &v.Title, &v.Status, &v.Held, &v.HasVideo); err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	return list, rows.Err()
}
