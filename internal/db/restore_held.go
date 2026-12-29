package db

import (
	"context"
	"database/sql"
	"time"
)

// Restored tells what a person has to look at after a restore: things outside of this computer do not go back in time.
type Restored struct {
	Posts    int  // posts that may be online already
	Drawings int  // paid requests whose result is being looked for, or which need a new consent
	Budget   bool // the copy does not know what the paid model has used since
	Gone     int  // sent posts and paid requests in work whose video or brand is newer than the copy
}

// A copy is older than the work that followed it, so its queue may hold posts that are online already. The present
// database, when it still exists, knows some of them. After a loss of the disk only the clock is left: whatever was
// due before now may have gone out. Such posts wait for a person, the rest of the queue goes on.

// RestoredQueue is the mark of a queue that came from a copy and that nobody has looked at yet.
const RestoredQueue = "restored_queue"

const knownSent = `CREATE TEMP TABLE restore_posts AS SELECT id FROM main.publications;
CREATE TEMP TABLE restore_sent AS SELECT * FROM main.publications
 WHERE commit_point_reached=1 OR status IN ('PUBLISHING','PUBLISHED','DRAFT_UPLOADED','ACTION_REQUIRED','NEEDS_HUMAN')`

// What this computer knows to be out stays out, with its link. A post that was planned anew after the copy went out under
// another record: the old one ends, and lostSent brings the record that was sent.
const keepSent = `UPDATE main.publications SET status='SUPERSEDED',updated_at=?1
 WHERE status NOT IN ('PUBLISHED','DRAFT_UPLOADED','SUPERSEDED') AND EXISTS(SELECT 1 FROM temp.restore_sent k
  WHERE k.status IN ('PUBLISHED','DRAFT_UPLOADED') AND k.variant_id=publications.variant_id AND k.account_id=publications.account_id
   AND k.id NOT IN (SELECT id FROM main.publications));
UPDATE main.publications AS p SET status=k.status,commit_point_reached=k.commit_point_reached,post_url=k.post_url,external_post_id=k.external_post_id,
 published_at=k.published_at,studio_visibility=k.studio_visibility,scheduled_at=k.scheduled_at,caption_text=k.caption_text,
 worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,error_code=NULL,error_reason=NULL,updated_at=?1
 FROM temp.restore_sent k WHERE k.id=p.id AND k.variant_id=p.variant_id AND k.account_id=p.account_id
  AND (k.status='PUBLISHED' AND p.status NOT IN ('PUBLISHED','SUPERSEDED') OR k.status='DRAFT_UPLOADED' AND p.status NOT IN ('PUBLISHED','DRAFT_UPLOADED','SUPERSEDED'))`

// A post that rests in the copy may have been repeated by hand since: every state that a press can send again is held.
// Only a post that was stopped before the last click, both then and now, keeps its own reason.
const holdSent = `UPDATE main.publications SET status='ACTION_REQUIRED',error_code='NEEDS_HUMAN',
 error_reason='Базу відновлено з копії: можливо, це відео вже на платформі. Перевірте канал перед повтором',
 commit_point_reached=1,worker_boot_id=NULL,locked_at=NULL,next_retry_at=NULL,updated_at=?1
 WHERE status='PUBLISHING' OR status='SCHEDULED' AND scheduled_at<=?1
 OR (status IN ('FAILED','QUARANTINE','ACTION_REQUIRED','NEEDS_HUMAN') OR status='EXPORTED' AND scheduled_at<=?1) AND id NOT IN (SELECT id FROM temp.restore_posts)
 OR status IN ('SCHEDULED','EXPORTED','FAILED','QUARANTINE','NEEDS_HUMAN','CANCELLED','ACTION_REQUIRED') AND EXISTS(SELECT 1 FROM temp.restore_sent k
  WHERE (k.id=publications.id OR k.variant_id=publications.variant_id AND k.account_id=publications.account_id)
   AND NOT (publications.status='ACTION_REQUIRED' AND k.status='ACTION_REQUIRED' AND k.commit_point_reached=0))`

const goneSent = `SELECT count(*) FROM temp.restore_sent WHERE id NOT IN (SELECT id FROM main.publications)
 AND (variant_id NOT IN (SELECT id FROM main.variants) OR account_id NOT IN (SELECT id FROM main.platform_accounts))`

// A post that was planned and sent after the copy is not in it. Without its record the video looks new for the channel.
const lostSent = `DELETE FROM temp.restore_sent WHERE id IN (SELECT id FROM main.publications)
 OR variant_id NOT IN (SELECT id FROM main.variants) OR account_id NOT IN (SELECT id FROM main.platform_accounts)
 OR EXISTS(SELECT 1 FROM main.publications p WHERE p.variant_id=restore_sent.variant_id AND p.account_id=restore_sent.account_id AND p.status<>'SUPERSEDED');
UPDATE temp.restore_sent SET status='ACTION_REQUIRED',error_code='NEEDS_HUMAN',worker_boot_id=NULL,locked_at=NULL,
 error_reason='Базу відновлено з копії під час відправлення. Перевірте канал перед повтором' WHERE status='PUBLISHING';
UPDATE temp.restore_sent SET campaign_id=NULL WHERE campaign_id NOT IN (SELECT id FROM main.channel_campaigns);
UPDATE temp.restore_sent SET redirect_slug=NULL WHERE redirect_slug IN (SELECT redirect_slug FROM main.publications WHERE redirect_slug IS NOT NULL);
INSERT INTO main.publications SELECT * FROM temp.restore_sent;`

// replaceQueue replaces the rows and holds everything that may have left this computer. It runs in the transaction of the
// restore: there is no moment when another process sees the old queue.
func replaceQueue(ctx context.Context, conn *sql.Conn, now time.Time) (out Restored, err error) {
	if _, err = conn.ExecContext(ctx, knownSent+";"+stashPaid); err != nil {
		return out, err
	}
	if err = replaceRows(ctx, conn); err != nil {
		return out, err
	}
	if _, err = conn.ExecContext(ctx, keepSent, FormatTime(now)); err != nil {
		return out, err
	}
	// The queue of the copy must not start by itself, even when the program dies right after this transaction, or when its
	// settings switch the autopilot on at every start. Only the owner takes this mark away.
	if _, err = conn.ExecContext(ctx, `INSERT INTO main.runtime_state(key,value,updated_at) VALUES('autopilot_enabled','false',?1),('`+RestoredQueue+`','true',?1)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=?1`, FormatTime(now)); err != nil {
		return out, err
	}
	res, err := conn.ExecContext(ctx, holdSent, FormatTime(now))
	if err != nil {
		return out, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return out, err
	}
	out.Posts = int(n)
	if err = conn.QueryRowContext(ctx, goneSent).Scan(&out.Gone); err != nil {
		return out, err
	}
	if _, err = conn.ExecContext(ctx, lostSent); err != nil {
		return out, err
	}
	var drawings int
	if err = conn.QueryRowContext(ctx, goneDrawings).Scan(&drawings); err != nil {
		return out, err
	}
	out.Gone += drawings
	if out.Drawings, err = keepDrawings(ctx, conn, now); err != nil {
		return out, err
	}
	if out.Budget, err = keepSpending(ctx, conn, now); err != nil {
		return out, err
	}
	_, err = conn.ExecContext(ctx, "DROP TABLE temp.restore_posts;DROP TABLE temp.restore_sent;"+dropPaid)
	return out, err
}
