package db

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func approvalFarm(t *testing.T) (producerFarm, time.Time, ProducerApproval) {
	return approvalFarmQuota(t, 15)
}

func approvalFarmQuota(t *testing.T, pct int) (producerFarm, time.Time, ProducerApproval) {
	t.Helper()
	f := newProducerFarm(t)
	ctx := t.Context()
	at := f.start.Add(72 * time.Hour)
	g := testGoal()
	g.ExperimentPct = pct
	g.Channels = []string{"one"}
	g.Days = 1
	g.Daily = 2
	g.BudgetCents = 0
	if _, err := f.SaveProducerGoal(ctx, f.brand, GoalChange{Goal: &g}, at); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Art", "History", "Culture"} {
		id := f.planTopic(name)
		for i := 1; i < 6; i++ {
			f.exec(`INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,created_at)
 VALUES(?1,?2,'',?1,'',1000,1,?3)`, fmt.Sprintf("%s%d", id, i), id, FormatTime(at))
		}
	}
	f.exec(`INSERT INTO footage_rights(rights_key,brand_id,kind,updated_at) SELECT 'path:'||file_path,?,'own',? FROM topic_shots`, f.brand, FormatTime(at))
	v, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1}, at)
	if err != nil {
		t.Fatal(err)
	}
	keys := []string{v.Current.Rows[0].Key, v.Current.Rows[1].Key}
	v, err = f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "replace", Revision: 1, GoalRevision: 1, Key: keys[1], Reason: "Change"}, at)
	if err != nil {
		t.Fatal(err)
	}
	return f, at, ProducerApproval{Revision: v.Current.Revision, GoalRevision: 1, Keys: keys}
}

func TestProducerOrderRace(t *testing.T) {
	f, at, a := approvalFarm(t)
	ctx := t.Context()
	done := make(chan []ProducerOrder, 2)
	for range 2 {
		go func() {
			jobs, err := f.ApproveProducerRows(ctx, f.brand, a, at)
			if err != nil {
				t.Error(err)
			}
			done <- jobs
		}()
	}
	jobs, again := <-done, <-done
	if len(jobs) != 2 || !reflect.DeepEqual(jobs, again) {
		t.Fatal(jobs, again)
	}
	v, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", Revision: 2, GoalRevision: 1}, at)
	if err != nil || len(v.Orders) != 2 || len(v.Current.Rows) != 0 {
		t.Fatal(v, err)
	}
	if got, err := f.ApproveProducerRows(ctx, f.brand, a, at); err != nil || !reflect.DeepEqual(got, jobs) {
		t.Fatal(got, err)
	}
	for range 2 {
		if err = f.CancelProducerOrder(ctx, f.brand, jobs[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	v, err = f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", Revision: 3, GoalRevision: 1}, at)
	if err != nil || len(v.Current.Rows) != 1 {
		t.Fatal(v, err)
	}
	job := jobs[1]
	f.exec("UPDATE platform_accounts SET account_status='WARMING_UP' WHERE id='one'")
	if _, _, err = f.BeginProducerOrder(ctx, f.brand, job.ID, at); err == nil {
		t.Fatal("paused")
	}
	f.exec("UPDATE platform_accounts SET account_status='ACTIVE' WHERE id='one'")
	at = at.AddDate(0, 0, 1)
	for range 2 {
		if _, _, err = f.BeginProducerOrder(ctx, f.brand, job.ID, at); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.CancelProducerOrder(ctx, f.brand, job.ID); err == nil {
		t.Fatal("cancelled after start")
	}
	topic, err := f.GetTopic(ctx, job.TopicID)
	if err != nil {
		t.Fatal(err)
	}
	b := Storyboard{ProducerOrder: job.ID, Hold: true, Script: "{}", Preset: job.Preset, Route: GeoRoute{Accounts: []string{"one"}}, ShotIDs: []string{job.TopicID}}
	f.exec("UPDATE footage_rights SET kind='denied' WHERE rights_key='path:'||?", job.TopicID)
	if _, err = f.CreateStoryboard(ctx, topic, b, at); err == nil {
		t.Fatal("rights withdrawn during writing")
	}
	f.exec("UPDATE footage_rights SET kind='own' WHERE rights_key='path:'||?", job.TopicID)
	variant, err := f.CreateStoryboard(ctx, topic, b, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.CreateStoryboard(ctx, topic, b, at); err == nil {
		t.Fatal("duplicate variant")
	}
	got, _, err := f.BeginProducerOrder(ctx, f.brand, job.ID, at)
	if err != nil || got.Variant != variant.ID || got.State != "draft" || len(got.Publications) != 0 {
		t.Fatal(got, err)
	}
	f.exec("UPDATE variants SET qc_status='PASSED',status='READY' WHERE id=?", variant.ID)
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at)
 VALUES('trace',?1,'one','youtube','SCHEDULED',?2,?2,?2)`, variant.ID, FormatTime(at))
	v, err = f.ProducerPlans(ctx, f.brand)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range v.Orders {
		if o.ID == job.ID && o.QC == "PASSED" && reflect.DeepEqual(o.Publications, []string{"trace"}) {
			return
		}
	}
	t.Fatal("missing publication trace")
}

func TestProducerOrderGuards(t *testing.T) {
	f, at, a := approvalFarm(t)
	ctx := t.Context()
	reject := func(a ProducerApproval, ts time.Time) {
		t.Helper()
		if _, err := f.ApproveProducerRows(ctx, f.brand, a, ts); err == nil {
			t.Fatal("unexpected approval")
		}
		if v, err := f.ProducerPlans(ctx, f.brand); err != nil || len(v.Orders) != 0 {
			t.Fatal("partial batch", err)
		}
	}
	stale := a
	stale.Revision--
	reject(stale, at)
	reject(a, at.AddDate(0, 0, 2))
	f.exec("UPDATE platform_accounts SET lock_daily_limit=1 WHERE id='one'")
	reject(a, at)
	f.exec("UPDATE platform_accounts SET lock_daily_limit=3 WHERE id='one'")
	f.exec(`UPDATE footage_rights SET platforms='["tiktok"]'`)
	reject(a, at)
	f.exec("UPDATE footage_rights SET platforms='[]'")
	v, err := f.GetProducerGoal(ctx, f.brand, at)
	if err != nil {
		t.Fatal(err)
	}
	v.Goal.Enabled = false
	if _, err = f.SaveProducerGoal(ctx, f.brand, GoalChange{Revision: 1, Goal: &v.Goal}, at); err != nil {
		t.Fatal(err)
	}
	reject(a, at)
	if _, err = f.ApproveProducerRows(ctx, f.brand, a, at); !errors.Is(err, ErrPlanConflict) {
		t.Fatal(err)
	}
}

// A model that did not answer leaves the order failed. The same order may be tried again or given up, and nothing
// of an older plan comes back.
func TestAFailedOrderIsTriedAgainOrCancelled(t *testing.T) {
	f, at, a := approvalFarm(t)
	ctx := t.Context()
	jobs, err := f.ApproveProducerRows(ctx, f.brand, a, at)
	if err != nil || len(jobs) != 2 {
		t.Fatal(jobs, err)
	}
	state := func(id string) string {
		t.Helper()
		var s string
		if err := f.reader.QueryRow("SELECT state FROM producer_orders WHERE id=?", id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	fail := func(id string) {
		t.Helper()
		if _, _, err := f.BeginProducerOrder(ctx, f.brand, id, at); err != nil {
			t.Fatal(err)
		}
		if err := f.CancelProducerOrder(ctx, f.brand, id); err == nil {
			t.Fatal("an order being written is not cancelled")
		}
		if err := f.FailProducerOrder(ctx, f.brand, id); err != nil || state(id) != "failed" {
			t.Fatal(state(id), err)
		}
	}
	first, second := jobs[0].ID, jobs[1].ID
	fail(first)
	fail(first) // the second try starts from «failed»
	fail(second)
	if err := f.CancelProducerOrder(ctx, f.brand, second); err != nil || state(second) != "cancelled" {
		t.Fatal(state(second), err)
	}
	if _, _, err := f.BeginProducerOrder(ctx, f.brand, second, at); !errors.Is(err, ErrPlanConflict) {
		t.Fatal("a cancelled order was started", err)
	}
	if _, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", Revision: a.Revision, GoalRevision: 1}, at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.BeginProducerOrder(ctx, f.brand, first, at); !errors.Is(err, ErrPlanConflict) || state(first) != "failed" {
		t.Fatal("an order of an old plan was started", err)
	}
}
