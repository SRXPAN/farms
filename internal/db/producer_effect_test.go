package db

import (
	"encoding/json"
	"testing"
	"time"
)

func TestProducerEffectScenarios(t *testing.T) {
	for _, c := range []struct {
		name string
		d    []float64
		want bool
	}{
		{"steady", []float64{19, 20, 21, 19, 21, 20}, true}, {"equal", []float64{0, 0, 0, 0, 0, 0}, false}, {"small", []float64{30, 30}, false}, {"spike", []float64{1, 1, 1, 1, 1, 1000}, false}, {"loss", []float64{20, 20, 20, 20, 20, 20}, false}} {
		t.Run(c.name, func(t *testing.T) {
			e := TrialEffect{Final: true, Protocol: TrialProtocol{TrialRequest: TrialRequest{PerArm: len(c.d), Minimum: 10}}}
			for i, d := range c.d {
				a, b := 10., 10+d
				e.Members = append(e.Members, PairEvidence{Number: i + 1, Arm: "A", Value: &a}, PairEvidence{Number: i + 1, Arm: "B", Value: &b})
			}
			if c.name == "loss" {
				e.Members[1].Value = nil
			}
			e.summarize()
			if e.Recommend != c.want || e.Low == nil || e.High == nil {
				t.Fatal(e)
			}
		})
	}
}

func TestProducerEffectCutoff(t *testing.T) {
	f, at, r := trialFarm(t, 100)
	ctx := t.Context()
	id, err := f.CreateProducerTrial(ctx, f.brand, r, at)
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range r.Orders {
		o, _, err := f.BeginProducerOrder(ctx, f.brand, key, at)
		if err != nil {
			t.Fatal(err)
		}
		topic, _ := f.GetTopic(ctx, o.TopicID)
		hook := "Title."
		if o.TrialArm == "B" {
			hook = "Title?"
		}
		v, err := f.CreateStoryboard(ctx, topic, Storyboard{ProducerOrder: o.ID, Hold: true, Script: `{"hook_text":"` + hook + `"}`, Preset: o.Preset, Route: GeoRoute{Accounts: []string{o.Account}}, ShotIDs: []string{o.TopicID}}, at)
		if err != nil {
			t.Fatal(err)
		}
		pub := key + "p"
		f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,published_at,created_at,updated_at,studio_visibility)
 VALUES(?1,?2,'one','youtube','PUBLISHED',?3,?3,?3,?3,'public')`, pub, v.ID, o.Slot)
		ts, _ := ParseTime(o.Slot)
		f.exec("INSERT INTO publication_metrics(publication_id,collected_at,views,origin) VALUES(?,?,?,'owner')", pub, FormatTime(ts.Add(24*time.Hour)), 100+i)
	}
	e, err := f.ProducerEffect(ctx, f.brand, id, at)
	if err != nil || e.Pairs != 0 || e.Final {
		t.Fatal(e, err)
	}
	e, err = f.ProducerEffect(ctx, f.brand, id, at.AddDate(0, 0, 8))
	if err != nil || e.Pairs != 1 || !e.Final || e.Recommend {
		t.Fatal(e, err)
	}
	if _, err = f.ProducerEffect(ctx, f.other, id, at); err == nil {
		t.Fatal("cross brand")
	}
	if err = f.DecideLearning(ctx, f.brand, LearningDecision{Trial: id, Action: "approved"}, at.AddDate(0, 0, 8)); err == nil {
		t.Fatal("small sample")
	}
	// A separately seeded accepted result exercises scope, expiry and rollback.
	e.Recommend = true
	raw, _ := json.Marshal(e)
	f.exec("INSERT INTO producer_learning VALUES(?,1,'approved',?,?,?)", id, string(raw), FormatTime(at), FormatTime(at.AddDate(0, 0, 30)))
	row := PlanRow{Account: "one", proposal: proposal{TopicID: "t1"}}
	check := func(brand string, when time.Time, want bool) {
		ok, err := applicableRule(ctx, f.reader, brand, id, "views", row, when)
		if err != nil || ok != want {
			t.Fatal(ok, err)
		}
	}
	check(f.brand, at, true)
	check(f.other, at, false)
	check(f.brand, at.AddDate(0, 0, 31), false)
	for _, enabled := range []bool{false, true} {
		raw, _ := json.Marshal(map[string]bool{"use_feedback": enabled})
		if err = f.ApplyStudioPatch(ctx, f.brand, StudioPatch{Editor: raw}, at); err != nil {
			t.Fatal(err)
		}
		check(f.brand, at, enabled)
	}
	if err = f.DecideLearning(ctx, f.brand, LearningDecision{Trial: id, Revision: 1, Action: "revoked"}, at); err != nil {
		t.Fatal(err)
	}
	check(f.brand, at, false)
}
