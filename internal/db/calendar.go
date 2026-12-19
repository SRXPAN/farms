package db

import (
	"context"
	"time"
)

type Slot struct {
	ID         string `json:"id"`
	Variant    string `json:"variant_id"`
	Account    string `json:"account_id"`
	Brand      string `json:"brand_name"`
	BrandID    string `json:"brand_id"`
	Platform   string `json:"platform"`
	Handle     string `json:"handle"`
	Status     string `json:"status"`
	Scheduled  string `json:"scheduled_at"`
	Previous   string `json:"previous_source_slot"`
	Published  string `json:"published_at"`
	Visibility string `json:"default_visibility"`
	Mode       string `json:"publish_mode"`
	Session    string `json:"session_status"`
	Screenshot bool   `json:"screenshot"`
	Health     string `json:"health_status"`
	Window     string `json:"window"`
}

func (s *Store) Calendar(ctx context.Context, start, end time.Time) ([]Slot, error) {
	// Compute the gap per donor, including the preceding slot outside the visible week.
	rows, err := s.reader.QueryContext(ctx, `WITH timeline AS (
 SELECT p.id,lag(p.scheduled_at) OVER (PARTITION BY c.source_id ORDER BY p.scheduled_at,p.id) previous
 FROM publications p JOIN variants v ON v.id=p.variant_id JOIN source_clips c ON c.id=v.clip_id
 WHERE p.status NOT IN ('SUPERSEDED','CANCELLED') AND p.scheduled_at<?)
 SELECT p.id,v.id,a.id,b.name,b.id,p.platform,a.handle,p.status,p.scheduled_at,coalesce(t.previous,''),
 coalesce(p.published_at,''),coalesce(p.studio_visibility,CASE WHEN p.status IN ('SCHEDULED','EXPORTED') THEN a.default_visibility ELSE '' END),
 COALESCE((SELECT 'adb_android' FROM account_device_bindings adb WHERE adb.account_id=a.id),
  CASE WHEN a.execution_mode='official_api' AND a.platform IN ('instagram','threads') THEN 'official_api' ELSE a.publish_mode END),
 a.session_status,a.last_error_screenshot!='',a.health_status,
 a.posting_window_start||'–'||a.posting_window_end||' '||b.target_timezone
 FROM timeline t JOIN publications p ON p.id=t.id JOIN variants v ON v.id=p.variant_id JOIN brands b ON b.id=v.brand_id
 JOIN platform_accounts a ON a.id=p.account_id
 WHERE p.scheduled_at>=?
 ORDER BY p.scheduled_at,p.id`, FormatTime(end), FormatTime(start))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	slots := []Slot{}
	for rows.Next() {
		var p Slot
		if err = rows.Scan(&p.ID, &p.Variant, &p.Account, &p.Brand, &p.BrandID, &p.Platform, &p.Handle, &p.Status,
			&p.Scheduled, &p.Previous, &p.Published, &p.Visibility, &p.Mode, &p.Session, &p.Screenshot, &p.Health, &p.Window); err != nil {
			return nil, err
		}
		slots = append(slots, p)
	}
	return slots, rows.Err()
}
