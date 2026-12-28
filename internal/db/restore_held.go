package db

import (
	"context"
	"database/sql"
	"time"
)

// A copy is older than the work that followed it, so its queue may hold posts that are online already. The present
// database, when it still exists, knows some of them. After a loss of the disk only the clock is left: whatever was
// due before now may have gone out. Such posts wait for a person, the rest of the queue goes on.

const knownSent = `CREATE TEMP TABLE restore_sent AS SELECT id FROM main.publications
 WHERE commit_point_reached=1 OR status IN ('PUBLISHED','DRAFT_UPLOADED','ACTION_REQUIRED','NEEDS_HUMAN')`

const holdSent = `UPDATE main.publications SET status='ACTION_REQUIRED',error_code='NEEDS_HUMAN',
 error_reason='Базу відновлено з копії: можливо, це відео вже на платформі. Перевірте канал перед повтором',
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,updated_at=?1
 WHERE status IN ('SCHEDULED','PUBLISHING') AND (scheduled_at<=?1 OR id IN (SELECT id FROM temp.restore_sent))`

// replaceQueue replaces the rows and holds every post the platform may already have. It runs in the transaction of the
// restore: there is no moment when another process sees the old queue.
func replaceQueue(ctx context.Context, conn *sql.Conn, now time.Time) (int, error) {
	if _, err := conn.ExecContext(ctx, knownSent); err != nil {
		return 0, err
	}
	if err := replaceRows(ctx, conn); err != nil {
		return 0, err
	}
	res, err := conn.ExecContext(ctx, holdSent, FormatTime(now))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	_, err = conn.ExecContext(ctx, "DROP TABLE temp.restore_sent")
	return int(n), err
}
