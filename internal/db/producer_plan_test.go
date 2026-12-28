package db

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func (f producerFarm) planTopic(name string) string {
	t := f.t
	topic, err := f.CreateTopic(t.Context(), f.brand, name, nil, f.start)
	if err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE topics SET min_clean_shots=1 WHERE id=?", topic.ID)
	f.exec(`INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,created_at)
 VALUES(?1,?1,'',?1,'',1000,1,?2)`, topic.ID, FormatTime(f.start))
	return topic.ID
}

func TestProducerPlanVersions(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	at := time.Date(2028, 3, 25, 12, 0, 0, 0, time.UTC)
	goal := testGoal()
	goal.Days = 1
	goal.Channels = []string{"one"}
	if _, err := f.SaveProducerGoal(ctx, f.brand, GoalChange{Goal: &goal}, at); err != nil {
		t.Fatal(err)
	}
	f.planTopic("A")
	f.planTopic("B")
	f.planTopic("Політика міста")
	f.exec("UPDATE topics SET query='a' WHERE id=?", f.planTopic("duplicate"))
	snapshot := func() string {
		var result string
		if err := f.reader.QueryRowContext(ctx, `SELECT json_array((SELECT count(*) FROM pipeline_events),(SELECT count(*) FROM variants),
 (SELECT group_concat(id||status||scheduled_at) FROM publications),(SELECT count(*) FROM shot_slots))`).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	before := snapshot()
	var rev int64
	change := func(action, key, reason string) *ProducerPlan {
		v, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: action, Revision: rev, GoalRevision: 1, Key: key, Reason: reason}, at)
		if err != nil {
			t.Fatal(action, err)
		}
		if rev > 0 && v.Previous.Revision != rev {
			t.Fatal(v.Previous)
		}
		rev++
		return v.Current
	}
	first := change("generate", "", "")
	if len(first.Rows) != 3 || planText(first.Rows[0].Topic) != "a" || first.Rows[1].Topic != "B" || first.Rows[2].Gap == "" {
		t.Fatal(first)
	}
	if !reflect.DeepEqual(first.Rows, change("generate", "", "").Rows) {
		t.Fatal("unstable")
	}
	key := first.Rows[0].Key
	pinned := change("pin", key, "").Rows[0]
	if !pinned.Pinned {
		t.Fatal(pinned)
	}
	for _, c := range []PlanChange{{Action: "reject", Key: key, Revision: rev, GoalRevision: 1, Reason: "x"}, {Action: "replace", Key: first.Rows[1].Key, Revision: rev, GoalRevision: 1}} {
		if _, err := f.ChangeProducerPlan(ctx, f.brand, c, at); err == nil {
			t.Fatal(c)
		}
	}
	if _, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1}, at); !errors.Is(err, ErrPlanConflict) {
		t.Fatal(err)
	}
	f.planTopic("C")
	next := change("replace", first.Rows[1].Key, "new")
	if next.Rows[1].Topic != "C" || next.Rows[2].Gap == "" {
		t.Fatal(next)
	}
	change("reject", first.Rows[1].Key, "bad")
	next = change("generate", "", "")
	if next.Rows[0] != pinned || next.Rows[1].TopicID != "" || next.Rejected["c"] != "bad" {
		t.Fatal(next)
	}
	if snapshot() != before {
		t.Fatal("production queue changed")
	}
	f.exec("UPDATE platform_accounts SET account_status='WARMING_UP' WHERE id='one'")
	if _, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1, Revision: rev}, at); err == nil {
		t.Fatal("lost pin")
	}
	change("unpin", key, "")
	if zero := change("generate", "", ""); len(zero.Rows) != 0 || zero.Blocked == "" {
		t.Fatal(zero)
	}
}

func TestProducerPlanEvidence(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	at := f.start.Add(27 * time.Hour)
	f.measure("missing", 24, 200, "owner", nil, nil)
	f.measure("late", 24, 100, "owner", nil, nil)
	for _, n := range []ProducerNote{
		{TopicID: "t1", Series: "City", Rejected: []string{"Hidden"}},
		{TopicID: f.planTopic("Train"), Series: "city", Promise: "hidden"},
		{TopicID: f.planTopic("Tram"), Series: "City", Promise: "Battery costs"},
		{TopicID: f.planTopic("Walk"), Series: "City", Promise: "Side streets", Rubric: "news"},
	} {
		if err := f.SaveProducerNote(ctx, f.brand, n); err != nil {
			t.Fatal(err)
		}
	}
	g := testGoal()
	g.Days = 1
	if _, err := f.SaveProducerGoal(ctx, f.brand, GoalChange{Goal: &g}, at); err != nil {
		t.Fatal(err)
	}
	v, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1}, at)
	if err != nil {
		t.Fatal(err)
	}
	r := v.Current.Rows
	if len(r) != 6 || r[0].Account != "one" || r[0].Topic != "Walk" || r[0].Evidence == "" || r[1].Gap == "" {
		t.Fatal(r)
	}
}

func TestProducerPlanCalendar(t *testing.T) {
	f := newProducerFarm(t)
	ctx := t.Context()
	g := testGoal()
	g.Channels = []string{"one"}
	at := time.Date(2028, 3, 25, 12, 0, 0, 0, time.UTC)
	days, err := planDays(at, g)
	if err != nil || days[1].Sub(days[0]) != 23*time.Hour || days[7].Format(time.DateOnly) != "2028-04-02" {
		t.Fatal(days, err)
	}
	if _, err = f.SaveProducerGoal(ctx, f.brand, GoalChange{Goal: &g}, at); err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE topics SET autopilot_enabled=1,posts_per_day=1 WHERE id='t1'")
	f.exec("UPDATE publications SET scheduled_at=? WHERE id='queued'", FormatTime(days[1].Add(-time.Second)))
	v, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1}, at)
	if err != nil || len(v.Current.Rows) != 14 || v.Current.Rows[2].Day != "2028-03-27" {
		t.Fatal(v.Current, err)
	}
	f.exec("UPDATE topics SET autopilot_enabled=0 WHERE id='t1'")
	v, err = f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", GoalRevision: 1, Revision: 1}, at)
	if err != nil || len(v.Current.Rows) != 20 || v.Current.Rows[2].Day != "2028-03-27" {
		t.Fatal(v.Current, err)
	}
}
