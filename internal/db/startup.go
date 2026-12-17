package db

import (
	"context"
	"database/sql"
	"time"
)

// StartupReport describes what an abrupt shutdown left behind.
type StartupReport struct {
	Jobs, Topics, Parts, ExpiredLeases int
	// Check counts submissions interrupted in the browser. They are never repeated automatically.
	Check int
}

// RecoverStartup returns interrupted work to its last calm checkpoint. The caller holds
// factory.lock, so every active state belongs to a process that no longer exists.
func (s *Store) RecoverStartup(ctx context.Context, bootID string, now time.Time, scanDirs ...string) (StartupReport, error) {
	var r StartupReport
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM publications p JOIN platform_accounts a ON a.id=p.account_id
 LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
 WHERE p.status='PUBLISHING' AND (p.commit_point_reached=1 OR a.publish_mode='camoufox' OR adb.device_id IS NOT NULL)`).Scan(&r.Check)
	if err != nil {
		return r, err
	}
	// Browser and ADB submissions first: the generic step would reschedule those before the commit point.
	if err = s.RecoverBrowser(ctx, now); err != nil {
		return r, err
	}
	if err = s.RecoverAndroid(ctx, now); err != nil {
		return r, err
	}
	jobs, err := s.RecoverStuckJobs(ctx, bootID, now, 30*time.Minute, scanDirs...)
	if err != nil {
		return r, err
	}
	r.Jobs, r.Parts = jobs.RecoveredJobs, jobs.RemovedPartFiles
	expired, err := s.RecoverExpiredStageLeases(ctx, now)
	if err != nil {
		return r, err
	}
	r.ExpiredLeases = expired
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE topics SET updated_at=?,
 status=CASE WHEN EXISTS(SELECT 1 FROM topic_shots WHERE topic_id=topics.id) THEN 'READY' ELSE 'NEW' END
 WHERE status='SCOUTING'`, FormatTime(now))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		r.Topics = int(n)
		return err
	})
	return r, err
}
