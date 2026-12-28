package db

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func testGoal() ProducerGoal {
	return ProducerGoal{Enabled: true, Metric: "views", Days: 7, Timezone: "Europe/Kyiv", Channels: []string{"one", "two"},
		Topics: []string{"  Міста  "}, Exclude: []string{"Політика"}, Daily: 9, ExperimentPct: 15, BudgetCents: 125}
}

func TestProducerGoalVersions(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	at := f.start.Add(48 * time.Hour)
	read := func() GoalView {
		v, err := f.GetProducerGoal(ctx, f.brand, at)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if v := read(); v.Revision != 0 || v.Goal.Enabled || v.Daily != 0 || len(v.Channels) != 2 {
		t.Fatal(v)
	}
	goal := testGoal()
	goal.Metric = "retention"
	v, err := f.SaveProducerGoal(ctx, f.brand, GoalChange{Goal: &goal}, at)
	if err != nil || v.Revision != 1 || v.Daily != 6 || read().Goal.Topics[0] != "Міста" {
		t.Fatal(v, err)
	}
	amount := int64(100)
	if !v.AllowsSpend(25, &amount) || v.AllowsSpend(26, &amount) || v.AllowsSpend(0, nil) {
		t.Fatal("budget boundary")
	}
	goal.Enabled = false
	v, err = f.SaveProducerGoal(ctx, f.brand, GoalChange{Revision: 1, Goal: &goal}, at)
	if err != nil || v.Daily != 0 || v.AllowsSpend(0, &amount) {
		t.Fatal(v, err)
	}
	if _, err = f.SaveProducerGoal(ctx, f.brand, GoalChange{Revision: 1, Goal: &goal}, at); !errors.Is(err, ErrGoalConflict) {
		t.Fatal(err)
	}
	v, err = f.SaveProducerGoal(ctx, f.brand, GoalChange{Revision: 2, Restore: 1}, at)
	if err != nil || v.Revision != 3 || !v.Goal.Enabled || read().Daily != 6 {
		t.Fatal(v, err)
	}
	f.exec("UPDATE platform_accounts SET lock_daily_limit=1 WHERE id='one'")
	if v = read(); v.Daily != 4 {
		t.Fatal(v)
	}
	f.exec("UPDATE platform_accounts SET health_status='COOLDOWN' WHERE id='two'")
	if v = read(); v.Daily != 1 {
		t.Fatal(v)
	}
	f.exec(`INSERT INTO channel_campaigns(id,channel_id,client_name,cta_text,target_videos,created_at,updated_at)
 VALUES('camp_test','one','Owner','Visit',2,?1,?1)`, FormatTime(at))
	if v = read(); v.Daily != 0 || v.Blocked == "" || v.Revision != 3 {
		t.Fatal(v)
	}
	other, err := f.GetProducerGoal(ctx, f.other, at)
	if err != nil || other.Revision != 0 || len(other.Channels) != 1 {
		t.Fatal(other, err)
	}
}

func TestProducerGoalValidation(t *testing.T) {
	f := newProducerFarm(t)
	for _, bad := range []func(*ProducerGoal){
		func(g *ProducerGoal) { g.Channels = []string{"outside"} },
		func(g *ProducerGoal) { g.Channels = []string{"two", "two"} },
		func(g *ProducerGoal) { g.Channels = nil },
		func(g *ProducerGoal) { g.Timezone = "bad/zone" },
		func(g *ProducerGoal) { g.Days = 0 },
		func(g *ProducerGoal) { g.ExperimentPct = 101 },
		func(g *ProducerGoal) { g.BudgetCents = -1 },
		func(g *ProducerGoal) { g.Exclude = []string{"міста"} },
		func(g *ProducerGoal) { g.Metric = "profit" },
		func(g *ProducerGoal) { g.Metric = "subscribers" },
		func(g *ProducerGoal) { g.Metric = "retention" },
	} {
		g := testGoal()
		bad(&g)
		if _, err := f.SaveProducerGoal(t.Context(), f.brand, GoalChange{Goal: &g}, f.start); err == nil || errors.Is(err, ErrGoalConflict) {
			t.Fatal(g, err)
		}
	}
	g := testGoal()
	g.BudgetCents, g.Daily = 0, 2
	v, err := f.SaveProducerGoal(t.Context(), f.brand, GoalChange{Goal: &g}, f.start)
	free, paid := int64(0), int64(1)
	if err != nil || v.Daily != 2 || !v.AllowsSpend(0, &free) || v.AllowsSpend(0, &paid) {
		t.Fatal(v, err)
	}
}

func TestProducerGoalConcurrentEditors(t *testing.T) {
	f := newProducerFarm(t)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			g := testGoal()
			_, err := f.SaveProducerGoal(t.Context(), f.brand, GoalChange{Goal: &g}, f.start)
			errs <- err
		})
	}
	wg.Wait()
	a, b := <-errs, <-errs
	if a != nil && b != nil || !errors.Is(a, ErrGoalConflict) && !errors.Is(b, ErrGoalConflict) {
		t.Fatal(a, b)
	}
}

func TestProducerGoalRegionAndMission(t *testing.T) {
	f := newProducerFarm(t)
	f.exec("UPDATE platform_accounts SET region_code='US' WHERE id='one'")
	f.exec("UPDATE region_policies SET max_daily_posts=1 WHERE region_code='US'")
	f.exec("UPDATE platform_accounts SET region_code='UK',mission='warmup' WHERE id='two'")
	g := testGoal()
	view, err := f.SaveProducerGoal(t.Context(), f.brand, GoalChange{Goal: &g}, f.start)
	if err != nil || view.Daily != 1 || view.Channels[0].Limit != 1 || view.Channels[1].Limit != 0 {
		t.Fatal(view, err)
	}
	f.exec("UPDATE region_policies SET enabled=0 WHERE region_code='US'")
	view, err = f.GetProducerGoal(t.Context(), f.brand, f.start)
	if err != nil || view.Revision != 1 || view.Daily != 0 || view.Blocked == "" {
		t.Fatal(view, err)
	}
	f.exec("UPDATE platform_accounts SET mission='growth' WHERE id='two'")
	view, err = f.GetProducerGoal(t.Context(), f.brand, f.start)
	if err != nil || view.Daily != 3 || view.Blocked != "" {
		t.Fatal(view, err)
	}
}
