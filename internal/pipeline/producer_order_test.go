package pipeline

import (
	"database/sql"
	"testing"

	"farms/internal/db"
)

func TestProducerOrderWriter(t *testing.T) {
	f := newMoneyFarm(t, func(string, int) string { return storyReply("City landscape", plainCaption, 7) })
	ctx := t.Context()
	if err := f.Store.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE platform_accounts SET account_status='ACTIVE',format_sec=40 WHERE id='acc_en'")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	goal := db.ProducerGoal{Enabled: true, Channels: []string{"acc_en"}, Days: 1, Daily: 1, Metric: "views", Timezone: "UTC"}
	if _, err := f.Store.SaveProducerGoal(ctx, "brand_en", db.GoalChange{Goal: &goal}, regressNow); err != nil {
		t.Fatal(err)
	}
	v, err := f.Store.ChangeProducerPlan(ctx, "brand_en", db.PlanChange{Action: "generate", GoalRevision: 1}, regressNow)
	if err != nil || len(v.Current.Rows) != 1 {
		t.Fatal(v, err)
	}
	jobs, err := f.Store.ApproveProducerRows(ctx, "brand_en", db.ProducerApproval{Revision: 1, GoalRevision: 1, Keys: []string{v.Current.Rows[0].Key}}, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.writeProducerOrder(ctx, "brand_en", jobs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.writeProducerOrder(ctx, "brand_en", jobs[0].ID)
	if err != nil || id != again || len(f.prompts) != 1 {
		t.Fatal(id, again, err, len(f.prompts))
	}
	var hold bool
	var dest string
	var count int
	if err = f.Store.Reader().QueryRowContext(ctx, "SELECT storyboard_hold,geo_targets,(SELECT count(*) FROM publications) FROM variants WHERE id=?", id).Scan(&hold, &dest, &count); err != nil || !hold || dest != `["acc_en"]` || count != 0 {
		t.Fatal(hold, dest, count, err)
	}
}
