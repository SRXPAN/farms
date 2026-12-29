package db

import (
	"context"
	"database/sql"
	"time"

	"farms/internal/cloudart"
)

// Money does not come back with a copy. Orders of drawings and the use of the paid model are kept as the present database
// knows them, and what nobody knows any more is treated as spent.

const stashPaid = `
CREATE TEMP TABLE restore_orders AS SELECT * FROM main.cloud_orders;
CREATE TEMP TABLE restore_calls AS SELECT * FROM main.cloud_calls;
CREATE TEMP TABLE restore_usage AS SELECT * FROM main.llm_usage;
CREATE TEMP TABLE restore_share AS SELECT * FROM main.usage_share;
CREATE TEMP TABLE restore_booked AS SELECT * FROM main.llm_reservations;`

const dropPaid = `DROP TABLE temp.restore_orders;DROP TABLE temp.restore_calls;DROP TABLE temp.restore_usage;
DROP TABLE temp.restore_share;DROP TABLE temp.restore_booked;`

const goneDrawings = `SELECT count(*) FROM temp.restore_calls WHERE state IN ('SENDING','SENT','UNKNOWN')
 AND order_id IN (SELECT id FROM temp.restore_orders WHERE brand_id NOT IN (SELECT id FROM main.brands))`

// The later record of an order wins. A request keeps the answer of the provider, whichever side has it, and a request that
// one side has sent never counts as unsent: the present file itself may be an old one. An attempt number taken by another
// request moves up.
const mergeDrawings = `
DELETE FROM temp.restore_orders WHERE brand_id NOT IN (SELECT id FROM main.brands)
 OR EXISTS(SELECT 1 FROM main.cloud_orders o WHERE o.id=restore_orders.id AND o.updated_at>restore_orders.updated_at);
UPDATE temp.restore_orders SET base_sha=coalesce(base_sha,(SELECT base_sha FROM main.cloud_orders o WHERE o.id=restore_orders.id));
DELETE FROM main.cloud_orders WHERE id IN (SELECT id FROM temp.restore_orders);
INSERT INTO main.cloud_orders SELECT * FROM temp.restore_orders;
UPDATE main.cloud_calls SET state=k.state,spent=max(k.spent,cloud_calls.spent),reserve_micro=max(k.reserve_micro,cloud_calls.reserve_micro),
 provider_id=k.provider_id,status_url=k.status_url,result_url=k.result_url,cancel_url=k.cancel_url,cancel_asked=k.cancel_asked,
 sha256=k.sha256,fit=k.fit,poses=k.poses,reason=k.reason,sent_at=k.sent_at,ended_at=k.ended_at
 FROM temp.restore_calls k WHERE k.id=cloud_calls.id AND NOT (cloud_calls.state='DONE' AND k.state<>'DONE'
  OR cloud_calls.state IN ('SENT','FAILED','CANCELED') AND k.state IN ('PLANNED','SENDING','UNKNOWN','LOST')
  OR cloud_calls.state IN ('SENDING','UNKNOWN','LOST') AND k.state='PLANNED');
UPDATE temp.restore_calls SET attempt=attempt+(SELECT max(attempt) FROM main.cloud_calls m WHERE m.order_id=restore_calls.order_id AND m.part=restore_calls.part)
 WHERE id NOT IN (SELECT id FROM main.cloud_calls) AND EXISTS(SELECT 1 FROM main.cloud_calls m JOIN temp.restore_calls k
  ON k.order_id=m.order_id AND k.part=m.part AND k.attempt=m.attempt AND k.id<>m.id WHERE m.order_id=restore_calls.order_id AND m.part=restore_calls.part);
INSERT INTO main.cloud_calls SELECT * FROM temp.restore_calls
 WHERE order_id IN (SELECT id FROM main.cloud_orders) AND id NOT IN (SELECT id FROM main.cloud_calls);`

const restoredNote = "Базу відновлено з копії. Надіслані малюнки звіряємо з fal.ai, нові потребують вашої згоди"

// Requests without an end are looked for at the provider, and an old consent does not pay for anything more. An order
// that rested goes back to work only to finish the search.
const holdDrawings = `
UPDATE main.cloud_calls SET state='CANCELED',ended_at=?1,reason='Базу відновлено з копії: малюнок не надсилали, потрібна нова згода'
 WHERE state='PLANNED' AND id IN (SELECT id FROM temp.restore_calls);
UPDATE main.cloud_calls SET state='UNKNOWN',reason='Базу відновлено з копії, звіряємо з fal.ai' WHERE state='SENDING';
UPDATE main.cloud_orders SET note=?2 WHERE id IN (SELECT order_id FROM main.cloud_calls WHERE ended_at=?1 OR state IN ('PLANNED','SENT','UNKNOWN'));
UPDATE main.cloud_orders SET state=CASE WHEN EXISTS(SELECT 1 FROM main.cloud_calls c WHERE c.order_id=cloud_orders.id AND c.part<>'trial'
  AND c.state IN ('PLANNED','SENT','UNKNOWN')) THEN 'BATCH' ELSE 'TRIAL' END,closed_at=NULL
 WHERE state NOT IN ('TRIAL','BATCH','STOP') AND id IN (SELECT order_id FROM main.cloud_calls WHERE state IN ('PLANNED','SENT','UNKNOWN'));
UPDATE main.cloud_orders SET until_at=?1 WHERE until_at>?1;
UPDATE main.cloud_orders SET state='REVIEW',edition=NULL WHERE state='DONE'
 AND NOT EXISTS(SELECT 1 FROM main.art_library a WHERE a.brand_id=cloud_orders.brand_id AND a.digest=cloud_orders.edition);`

func keepDrawings(ctx context.Context, conn *sql.Conn, now time.Time) (int, error) {
	ts := FormatTime(now.UTC())
	if _, err := conn.ExecContext(ctx, mergeDrawings); err != nil {
		return 0, err
	}
	if _, err := conn.ExecContext(ctx, holdDrawings, ts, restoredNote); err != nil {
		return 0, err
	}
	if err := assumeSent(ctx, conn, ts); err != nil {
		return 0, err
	}
	var n int
	err := conn.QueryRowContext(ctx, `SELECT count(*) FROM main.cloud_calls WHERE state IN ('SENT','UNKNOWN') OR state='CANCELED' AND ended_at=?`, ts).Scan(&n)
	return n, err
}

// assumeSent handles requests that only the copy knows: its original may have sent them a minute later. They count as
// spent and are looked for by their seed among everything between the copy and now.
func assumeSent(ctx context.Context, conn *sql.Conn, now string) error {
	rows, err := conn.QueryContext(ctx, `SELECT c.id,c.part='trial',o.updated_at,o.price_draw,o.price_edit,json_array_length(o.refs)
 FROM main.cloud_calls c JOIN main.cloud_orders o ON o.id=c.order_id WHERE c.state='PLANNED'`)
	if err != nil {
		return err
	}
	type call struct {
		id, since string
		reserve   int64
	}
	var list []call
	for rows.Next() {
		var c call
		var o cloudart.Order
		var trial bool
		pictures := 0
		if err := rows.Scan(&c.id, &trial, &c.since, &o.PriceDraw, &o.PriceEdit, &pictures); err != nil {
			_ = rows.Close()
			return err
		}
		if !trial {
			pictures = 1
		}
		_, c.reserve = o.Cost(pictures)
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, c := range list {
		if _, err := conn.ExecContext(ctx, `UPDATE main.cloud_calls SET state='UNKNOWN',spent=1,reserve_micro=?,sent_at=?,ended_at=?,
 reason='Копія не знає, чи малюнок уже надіслано. Звіряємо з fal.ai' WHERE id=?`, c.reserve, c.since, now, c.id); err != nil {
			return err
		}
	}
	return nil
}

// A row of the present ledger is the same as a row of the copy when the number, the time and the model agree. Other rows
// are added: with their own number while no number is taken, else after the last one. A reservation has no time of its own.
// It is the same one when both sides booked it for the same use, or while the present ledger goes on from the copy (?1).
const mergeSpending = `
CREATE TEMP TABLE restore_same AS SELECT k.id FROM temp.restore_usage k JOIN main.llm_usage m ON m.id=k.id AND m.at=k.at AND m.model=k.model;
CREATE TEMP TABLE restore_twin AS SELECT k.id FROM temp.restore_booked k JOIN main.llm_reservations m ON m.id=k.id AND m.day=k.day AND m.job=k.job
 WHERE iif(m.usage_id IS NULL OR k.usage_id IS NULL,?1,m.usage_id=k.usage_id AND k.usage_id IN (SELECT id FROM temp.restore_same));
UPDATE main.llm_usage SET cost_micro=k.cost_micro FROM temp.restore_usage k
 WHERE k.id=llm_usage.id AND k.cost_micro IS NOT NULL AND llm_usage.cost_micro IS NULL AND k.id IN (SELECT id FROM temp.restore_same);
UPDATE main.usage_share SET amount_micro=k.amount_micro FROM temp.restore_share k WHERE k.usage_id=usage_share.usage_id
 AND k.account_id=usage_share.account_id AND usage_share.amount_micro IS NULL AND k.usage_id IN (SELECT id FROM temp.restore_same);
CREATE TEMP TABLE restore_shift AS SELECT
 iif(EXISTS(SELECT 1 FROM temp.restore_usage k JOIN main.llm_usage m ON m.id=k.id WHERE k.id NOT IN (SELECT id FROM temp.restore_same)),
  (SELECT max(id) FROM main.llm_usage),0) usage,
 iif(EXISTS(SELECT 1 FROM temp.restore_booked k JOIN main.llm_reservations m ON m.id=k.id WHERE k.id NOT IN (SELECT id FROM temp.restore_twin)),
  (SELECT max(id) FROM main.llm_reservations),0) booked;
INSERT INTO main.llm_usage(id,at,model,local,input_tokens,output_tokens,cost_micro,success,job,variant_id)
 SELECT id+(SELECT usage FROM temp.restore_shift),at,model,local,input_tokens,output_tokens,cost_micro,success,job,variant_id
 FROM temp.restore_usage WHERE id NOT IN (SELECT id FROM temp.restore_same);
INSERT INTO main.usage_share(usage_id,account_id,amount_micro) SELECT usage_id+(SELECT usage FROM temp.restore_shift),account_id,amount_micro
 FROM temp.restore_share WHERE usage_id NOT IN (SELECT id FROM temp.restore_same);
UPDATE temp.restore_booked SET usage_id=usage_id+(SELECT usage FROM temp.restore_shift)
 WHERE usage_id IS NOT NULL AND usage_id NOT IN (SELECT id FROM temp.restore_same);
UPDATE main.llm_reservations SET tokens=k.tokens,usage_id=k.usage_id FROM temp.restore_booked k
 WHERE k.id=llm_reservations.id AND k.id IN (SELECT id FROM temp.restore_twin) AND llm_reservations.usage_id IS NULL;
INSERT INTO main.llm_reservations(id,day,job,tokens,usage_id) SELECT id+(SELECT booked FROM temp.restore_shift),day,job,tokens,
 iif(usage_id IN (SELECT usage_id FROM main.llm_reservations WHERE usage_id IS NOT NULL),NULL,usage_id) FROM temp.restore_booked k
 WHERE id NOT IN (SELECT id FROM temp.restore_twin);`

// keepSpending keeps the use of the paid model. When the present database does not continue the ledger of the copy, the
// use since the copy is unknown: one entry without a price stops the paid model until the owner names the sum.
func keepSpending(ctx context.Context, conn *sql.Conn, now time.Time) (unknown bool, err error) {
	var used, follows bool
	err = conn.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM main.llm_usage WHERE local=0),EXISTS(SELECT 1 FROM temp.restore_usage k
 JOIN main.llm_usage m ON m.id=k.id AND m.at=k.at AND m.model=k.model WHERE m.id=(SELECT max(id) FROM main.llm_usage WHERE local=0))`).Scan(&used, &follows)
	if err != nil {
		return false, err
	}
	unknown = used && !follows
	if _, err = conn.ExecContext(ctx, mergeSpending, follows); err != nil || !unknown {
		return unknown, dropMerge(ctx, conn, err)
	}
	res, err := conn.ExecContext(ctx, `INSERT INTO main.llm_usage(at,model,local,cost_micro,success,job) VALUES(?,'Витрати після копії бази',0,NULL,0,'restore')`,
		FormatTime(now.UTC()))
	if err == nil {
		var id int64
		if id, err = res.LastInsertId(); err == nil {
			err = allocate(ctx, conn, id, []string{""}, nil)
		}
	}
	return true, dropMerge(ctx, conn, err)
}

func dropMerge(ctx context.Context, conn *sql.Conn, err error) error {
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "DROP TABLE temp.restore_same;DROP TABLE temp.restore_twin;DROP TABLE temp.restore_shift")
	return err
}
