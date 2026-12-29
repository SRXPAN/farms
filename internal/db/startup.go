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

// A stored Meta container between status polls has no local worker to recover.
const pollingMeta = `EXISTS(SELECT 1 FROM meta_containers m JOIN platform_accounts a2 ON a2.id=p.account_id
 WHERE m.publication_id=p.id AND m.status='IN_PROGRESS' AND a2.execution_mode='official_api'
 AND p.next_retry_at IS NOT NULL AND m.container_id!='')`

// RecoverStartup requires factory.lock and the collect, produce and publish OS locks.
func (s *Store) RecoverStartup(ctx context.Context, bootID string, now time.Time, scanDirs ...string) (StartupReport, error) {
	var r StartupReport
	err := s.reader.QueryRowContext(ctx, `SELECT count(*) FROM publications p JOIN platform_accounts a ON a.id=p.account_id
 LEFT JOIN account_device_bindings adb ON adb.account_id=a.id
 WHERE p.status='PUBLISHING' AND NOT `+pollingMeta+` AND (p.commit_point_reached=1 OR a.publish_mode='camoufox' OR adb.device_id IS NOT NULL)`).Scan(&r.Check)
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
	if err = s.recoverBusyDevices(ctx, now); err != nil {
		return r, err
	}
	r.Topics, err = s.recoverTopics(ctx, now)
	return r, err
}

// RecoverProduction runs with exclusive stage_produce ownership, never touching deliveries or phones.
func (s *Store) RecoverProduction(ctx context.Context, bootID string, now time.Time) error {
	if _, err := s.recoverStuckJobs(ctx, bootID, now, 30*time.Minute, false); err != nil {
		return err
	}
	_, err := s.recoverTopics(ctx, now)
	return err
}

func (s *Store) recoverTopics(ctx context.Context, now time.Time) (int, error) {
	var count int
	err := s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, `UPDATE topics SET updated_at=?,
 status=CASE WHEN EXISTS(SELECT 1 FROM topic_shots WHERE topic_id=topics.id) THEN 'READY' ELSE 'NEW' END
 WHERE status='SCOUTING'`, FormatTime(now))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		count = int(n)
		if err != nil {
			return err
		}
		// No writer is alive here. The order waits again, so it can be cancelled even when the producer is off.
		_, err = c.ExecContext(ctx, `UPDATE producer_orders SET state='queued' WHERE state='writing'`)
		return err
	})
	return count, err
}
