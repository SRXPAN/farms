package db

import (
	"reflect"
	"testing"
	"time"
)

func TestProducerWeek(t *testing.T) {
	f, at, a := approvalFarm(t)
	ctx := t.Context()
	before, err := f.ProducerPilot(ctx, f.brand, at)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := f.ApproveProducerRows(ctx, f.brand, a, at)
	if err != nil {
		t.Fatal(err)
	}
	read := func(cut time.Time) PilotView {
		t.Helper()
		v, err := f.ProducerPilot(ctx, f.brand, cut)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	change := func(mode string, rev int) {
		t.Helper()
		if err := f.ChangePilot(ctx, f.brand, PilotChange{Mode: mode, Revision: rev}, at); err != nil {
			t.Fatal(err)
		}
	}
	change("observe", 0)
	if _, _, err = f.BeginProducerOrder(ctx, f.brand, jobs[0].ID, at); err == nil {
		t.Fatal("observation executed")
	}
	if err = f.ChangePilot(ctx, f.other, PilotChange{Mode: "observe"}, at); err == nil {
		t.Fatal("second pilot")
	}
	change("off", 1)
	if _, err = f.ChangeProducerPlan(ctx, f.brand, PlanChange{Revision: 2, GoalRevision: 1, Action: "generate"}, at); err == nil {
		t.Fatal("off")
	}
	orders, err := f.ProducerPlans(ctx, f.brand)
	if err != nil || len(orders.Orders) != 2 || orders.Orders[0].State != "queued" {
		t.Fatal(orders, err)
	}
	change("manual", 2)
	if _, _, err = f.BeginProducerOrder(ctx, f.brand, jobs[0].ID, at); err != nil {
		t.Fatal(err)
	}
	later := read(at.AddDate(0, 0, 9))
	if later.Week.Accepted != 2 || later.Week.Planned != 2 || later.Week.Delivered != 0 {
		t.Fatal(later)
	}
	again := read(at)
	if !reflect.DeepEqual(before.Week, again.Week) {
		t.Fatal(before, again)
	}
	f.measure("first", 25, 9999, "owner", nil, nil)
	// An observation from a later week must not influence the earlier cutoff.
	prior := read(at.AddDate(0, 0, -1))
	f.exec("INSERT INTO llm_usage(at,model,local,cost_micro,success) VALUES(?,'x',0,200,1)", FormatTime(at.AddDate(0, 0, 7)))
	f.exec("INSERT INTO usage_share SELECT max(id),'one',200 FROM llm_usage")
	if !reflect.DeepEqual(prior, read(at.AddDate(0, 0, -1))) {
		t.Fatal("future leakage")
	}
}
