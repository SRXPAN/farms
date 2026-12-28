package db

import (
	"database/sql"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func trialFarm(t *testing.T, pct int) (producerFarm, time.Time, TrialRequest) {
	f, at, a := approvalFarmQuota(t, pct)
	jobs, err := f.ApproveProducerRows(t.Context(), f.brand, a, at)
	if err != nil {
		t.Fatal(err)
	}
	req := TrialRequest{Hypothesis: "More views with a question", Metric: "views", Minimum: 20, PerArm: 1, Hours: 24, Deadline: at.AddDate(0, 0, 6).Format(time.DateOnly), Orders: []string{jobs[0].ID, jobs[1].ID}}
	return f, at, req
}

func TestProducerTrialPairing(t *testing.T) {
	slots := []trialSlot{
		{id: "b", channel: "one", genre: "city", day: "2027-01-02"},
		{id: "d", channel: "two", genre: "city", day: "2027-01-03"},
		{id: "c", channel: "one", genre: "city", day: "2027-01-04"},
		{id: "a", channel: "one", genre: "city", day: "2027-01-01"},
		{id: "e", channel: "one", genre: "city", day: "2027-01-05"},
		{id: "f", channel: "two", genre: "city", day: "2027-01-03"},
	}
	pairs, err := pairSlots(slots)
	if err != nil || len(pairs) != 3 || pairs[0][0].id != "a" || pairs[0][1].id != "b" || pairs[1][1].id != "e" || pairs[2][1].id != "f" {
		t.Fatal(pairs, err)
	}
	slots[0].genre = "travel"
	if _, err = pairSlots(slots); err == nil {
		t.Fatal("unbalanced")
	}
}

func TestProducerTrialGuards(t *testing.T) {
	ctx := t.Context()
	f, at, r := trialFarm(t, 50)
	if _, err := f.CreateProducerTrial(ctx, f.brand, r, at); err == nil || !strings.Contains(err.Error(), "місць") {
		t.Fatal(err)
	}
	f, at, r = trialFarm(t, 100)
	reject := func(q TrialRequest) {
		t.Helper()
		if _, err := f.CreateProducerTrial(ctx, f.brand, q, at); err == nil {
			t.Fatal(q)
		}
	}
	bad := r
	bad.Minimum = 0
	reject(bad)
	bad = r
	bad.Deadline = at.AddDate(0, 0, 1).Format(time.DateOnly)
	reject(bad)
	bad = r
	bad.Orders = []string{r.Orders[0], r.Orders[0]}
	reject(bad)
	if _, err := f.CreateProducerTrial(ctx, f.other, r, at); err == nil {
		t.Fatal("wrong brand")
	}
	if _, _, err := f.BeginProducerOrder(ctx, f.brand, r.Orders[0], at); err != nil {
		t.Fatal(err)
	}
	reject(r)
	if trials, err := f.ProducerTrials(ctx, f.brand, at); err != nil || len(trials) != 0 {
		t.Fatal(trials, err)
	}
}

func TestProducerTrialConcurrent(t *testing.T) {
	ctx := t.Context()
	f, at, r := trialFarm(t, 100)
	other := r
	other.Minimum++
	done := make(chan error, 2)
	for _, req := range []TrialRequest{r, other} {
		go func() { _, err := f.CreateProducerTrial(ctx, f.brand, req, at); done <- err }()
	}
	a, b := <-done, <-done
	if (a == nil) == (b == nil) || !errors.Is(errors.Join(a, b), ErrTrialConflict) {
		t.Fatal(a, b)
	}
	trials, err := f.ProducerTrials(ctx, f.brand, at)
	if err != nil || len(trials) != 1 || len(trials[0].Members) != 2 {
		t.Fatal(trials, err)
	}
	trial := trials[0]
	if trial.Members[0].Arm != "A" || trial.Members[1].Arm != "B" || trial.Members[0].Order == trial.Members[1].Order {
		t.Fatal(trial)
	}
	id, err := f.CreateProducerTrial(ctx, f.brand, trial.Protocol.TrialRequest, at)
	if err != nil || id != trial.ID {
		t.Fatal(id, err)
	}
	if err = f.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE producer_trials SET protocol='{}'")
		return err
	}); err == nil {
		t.Fatal("mutable protocol")
	}
	if err = f.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, "UPDATE producer_arms SET pair_no=10")
		return err
	}); err == nil {
		t.Fatal("mutable assignment")
	}
	again, err := f.ProducerTrials(ctx, f.brand, at)
	if err != nil || !reflect.DeepEqual(trials, again) {
		t.Fatal(again, err)
	}
}

func TestProducerTrialSnapshot(t *testing.T) {
	ctx := t.Context()
	f, at, r := trialFarm(t, 100)
	if _, err := f.CreateProducerTrial(ctx, f.brand, r, at); err != nil {
		t.Fatal(err)
	}
	trials, err := f.ProducerTrials(ctx, f.brand, at)
	if err != nil {
		t.Fatal(err)
	}
	m := trials[0].Members[0]
	o, _, err := f.BeginProducerOrder(ctx, f.brand, m.Order, at)
	if err != nil || o.TrialArm != "A" {
		t.Fatal(o, err)
	}
	topic, err := f.GetTopic(ctx, o.TopicID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.CreateStoryboard(ctx, topic, Storyboard{ProducerOrder: o.ID, Hold: true, Script: `{"hook_text":"Changed?"}`, Preset: o.Preset, Route: GeoRoute{Accounts: []string{o.Account}}, ShotIDs: []string{o.TopicID}}, at)
	if err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE variants SET qc_status='FAILED' WHERE id=?", v.ID)
	after := at.AddDate(0, 0, 3)
	trials, err = f.ProducerTrials(ctx, f.brand, after)
	if err != nil || trials[0].Losses["A"] != 1 || trials[0].Losses["B"] != 1 || trials[0].Members[0].Loss != "Відхилено QC" || trials[0].Members[1].Loss != "Пропущено слот" {
		t.Fatal(trials, err)
	}
	f.exec("UPDATE variants SET qc_status='PASSED',status='READY' WHERE id=?", v.ID)
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,published_at,created_at,updated_at,studio_visibility)
 VALUES('trial_pub',?1,'one','youtube','PUBLISHED',?2,?2,?2,?2,'public')`, v.ID, o.Slot)
	f.exec(`UPDATE variants SET script_json='{"hook_text":"Edited."}' WHERE id=?`, v.ID)
	trials, err = f.ProducerTrials(ctx, f.brand, after)
	if err != nil || trials[0].Deviations["A"] != 1 || trials[0].Members[0].Actual != "B" || trials[0].Losses["A"] != 0 {
		t.Fatal(trials, err)
	}
}
