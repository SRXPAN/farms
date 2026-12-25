package db

import (
	"context"
	"time"
)

// StuckPublication is an automatic slot that should have gone out but did not, with the most
// likely reason: the channel's last guard hold, a missing sign-in or the posting rules.
type StuckPublication struct {
	ID       string
	Channel  string
	Handle   string
	Platform string
	Reason   string
}

// StuckPublications lists automatic slots overdue since before cutoff on channels the owner did not
// stop himself (banned, paused and Shield cooldown are reported elsewhere).
func (s *Store) StuckPublications(ctx context.Context, cutoff time.Time) ([]StuckPublication, error) {
	rows, err := s.reader.QueryContext(ctx, `
SELECT p.id, a.id, a.handle, a.platform, coalesce((SELECT e.message FROM channel_events e
  WHERE e.channel_id=a.id AND e.kind IN ('guard_hold','guard_reject') AND e.created_at>=?1 ORDER BY e.id DESC LIMIT 1),
 CASE WHEN a.session_status NOT IN ('ACTIVE','VALID') AND a.execution_mode!='official_api' THEN 'потрібен вхід у Studio або телефон'
      ELSE 'перевірте години, ліміт і чергу каналу' END)
FROM publications p JOIN platform_accounts a ON a.id=p.account_id
LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
WHERE p.status='SCHEDULED' AND p.scheduled_at<?1
  AND (adb.device_id IS NOT NULL OR a.publish_mode='camoufox' OR (a.execution_mode='official_api' AND a.platform IN ('instagram','threads')))
  AND a.account_status IN ('ACTIVE','WARMING_UP') AND a.health_status IN ('HEALTHY','SHADOWBAN_SUSPECTED')
ORDER BY p.scheduled_at, p.id`, FormatTime(cutoff))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StuckPublication
	for rows.Next() {
		var p StuckPublication
		if err := rows.Scan(&p.ID, &p.Channel, &p.Handle, &p.Platform, &p.Reason); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
