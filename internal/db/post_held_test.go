package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A post that waits or may be online keeps its film. One that was cancelled or has failed before the sending does not,
// otherwise the video could be neither checked, nor made again, nor corrected.
func TestAPostKeepsItsFilmOnlyWhileItMatters(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		status string
		sent   int
		held   bool // the film stays as it is
	}{
		{"SCHEDULED", 0, true}, {"EXPORTED", 0, true}, {"PUBLISHED", 1, true},
		{"CANCELLED", 0, false}, {"CANCELLED", 1, true},
		{"FAILED", 0, false}, {"FAILED", 1, true}, {"SUPERSEDED", 0, false},
	} {
		f := newDecisionFarm(t)
		f.exec("UPDATE variants SET status='READY'")
		f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('a1',?1,'youtube','@x','manual_outbox','ACTIVE',?2,?2)`, f.brand, FormatTime(decided))
		f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,commit_point_reached,scheduled_at,created_at,updated_at)
 VALUES('p1','v1','a1','youtube',?,?,'2027-03-04T09:00:00Z','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`, c.status, c.sent)
		view, err := f.GetVariantView(ctx, "v1")
		if err != nil || view.PostHeld != c.held {
			t.Fatal(c, view.PostHeld, err)
		}
		if err := f.ReopenCheck(ctx, view.Variant, decided); (err != nil) != c.held {
			t.Fatal("another check:", c, err)
		}
		var post string
		if err := f.reader.QueryRow("SELECT status FROM publications").Scan(&post); err != nil {
			t.Fatal(err)
		}
		// The words of a failed post belong to the old film, so it cannot be repeated by itself.
		if want := map[bool]string{true: "SUPERSEDED", false: c.status}[c.status == "FAILED" && c.sent == 0]; post != want {
			t.Fatal(c, post)
		}
		for name, reject := range map[string]func() error{
			"studio":   func() error { return f.RejectVariantToQuarantine(ctx, "v1", decided) },
			"telegram": func() error { return f.RejectVariant(ctx, "v1", decided) },
			"keep":     func() error { return f.KeepInReview(ctx, "v1", decided) },
		} {
			f.exec("UPDATE variants SET status='READY'")
			f.exec("UPDATE publications SET status=?", c.status)
			if err := reject(); (err != nil) != c.held {
				t.Fatal("put aside:", name, c, err)
			}
		}
	}
}

// The order of a deleted draft leaves the plan with it, and an order whose writer has died can be cancelled.
func TestAnOrderDoesNotOutliveItsWork(t *testing.T) {
	f, at, a := approvalFarm(t)
	ctx := t.Context()
	jobs, err := f.ApproveProducerRows(ctx, f.brand, a, at)
	if err != nil {
		t.Fatal(err)
	}
	job := jobs[0]
	if _, _, err = f.BeginProducerOrder(ctx, f.brand, job.ID, at); err != nil {
		t.Fatal(err)
	}
	topic, err := f.GetTopic(ctx, job.TopicID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := f.CreateStoryboard(ctx, topic, Storyboard{ProducerOrder: job.ID, Hold: true, Script: "{}", Preset: job.Preset,
		Route: GeoRoute{Accounts: []string{job.Account}}, ShotIDs: []string{job.TopicID + "1"}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.DeleteVideo(ctx, v.ID); err != nil {
		t.Fatal(err)
	}
	if o, err := findOrder(ctx, f.reader, f.brand, job.ID); err != nil || o.State != "cancelled" || o.Variant != "" {
		t.Fatal("the order holds the day of a deleted draft:", o, err)
	}
	if _, _, err = f.BeginProducerOrder(ctx, f.brand, job.ID, at); !errors.Is(err, ErrPlanConflict) {
		t.Fatal(err)
	}
	plan, err := f.ChangeProducerPlan(ctx, f.brand, PlanChange{Action: "generate", Revision: 2, GoalRevision: 1}, at)
	if err != nil || len(plan.Current.Rows) != 1 {
		t.Fatal("the day is not free:", plan.Current, err)
	}

	if _, _, err = f.BeginProducerOrder(ctx, f.brand, jobs[1].ID, at); err != nil {
		t.Fatal(err)
	}
	if err = f.CancelProducerOrder(ctx, f.brand, jobs[1].ID); err == nil {
		t.Fatal("a text that is being written is cancelled")
	}
	if err = f.RecoverProduction(ctx, "next", at); err != nil {
		t.Fatal(err)
	}
	if err = f.CancelProducerOrder(ctx, f.brand, jobs[1].ID); err != nil {
		t.Fatal("the order of a dead writer stays for ever:", err)
	}

	f, at, a = approvalFarm(t)
	if jobs, err = f.ApproveProducerRows(ctx, f.brand, a, at); err != nil {
		t.Fatal(err)
	}
	if _, err = f.DeleteTopic(ctx, jobs[0].TopicID); err != nil {
		t.Fatal(err)
	}
	if o, err := findOrder(ctx, f.reader, f.brand, jobs[0].ID); err != nil || o.State != "cancelled" {
		t.Fatal("the order of a deleted topic holds its day:", o, err)
	}
}

func TestATopicOfTheGoalAndTheCatalogueCountsOnce(t *testing.T) {
	at := decided
	var items []signalItem
	for i, hours := range []int{2, 30, 200, 210, 220} {
		items = append(items, signalItem{title: "Bus " + string(rune('a'+i)), key: string(rune('a' + i)), origin: "hackernews", published: at.Add(-time.Duration(hours) * time.Hour)})
	}
	for _, labels := range [][]string{{"Bus"}, {"Bus", "bus"}, {"Bus", "BUS!", "bus"}} {
		if got := groupSignals(items, labels, nil, nil, at); len(got) != 0 {
			t.Fatal("two mentions after three are not a rise:", labels, got)
		}
	}
	items[3].title, items[4].title = "Bus b?", "Bus a?" // the latest are the last now
	if got := groupSignals(items, []string{"Bus", "bus"}, nil, nil, at); len(got) != 1 || got[0].Recent != 2 || got[0].Base != 3 || got[0].Questions != 2 {
		t.Fatal(got)
	}
}

// A post of a banned channel moves to another channel of the brand only when the video is not planned there already.
func TestAPostOfABannedChannelIsRepeatedOnce(t *testing.T) {
	ctx := context.Background()
	for _, planned := range []bool{false, true} {
		f := newDecisionFarm(t)
		for id, status := range map[string]string{"banned": "BANNED", "good": "ACTIVE"} {
			f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES(?1,?2,'youtube','@'||?1,'manual_outbox',?3,?4,?4)`,
				id, f.brand, status, FormatTime(decided))
		}
		post := `INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,created_at,updated_at) VALUES(?1,'v1',?1,'youtube',?2,'2027-03-04T09:00:00Z','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`
		f.exec(post, "banned", "FAILED")
		if planned {
			f.exec(post, "good", "SCHEDULED")
		}
		if _, err := f.ManualRetry(ctx, "publication", "banned", false, decided); (err != nil) != planned {
			t.Fatal(planned, err)
		}
		want := "good SCHEDULED"
		if planned {
			want = "banned FAILED" // it would only wait on a channel that publishes nothing
		}
		var got string
		if err := f.reader.QueryRow("SELECT account_id||' '||status FROM publications WHERE id='banned'").Scan(&got); err != nil || got != want {
			t.Fatal(planned, got, err)
		}
	}
}

// The post may be online in the banned channel. Even a forced repeat does not turn its record into a post of another one.
func TestABannedChannelKeepsItsMemory(t *testing.T) {
	ctx, f := context.Background(), newDecisionFarm(t)
	for id, status := range map[string]string{"banned": "BANNED", "good": "ACTIVE"} {
		f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES(?1,?2,'youtube','@'||?1,'manual_outbox',?3,?4,?4)`,
			id, f.brand, status, FormatTime(decided))
	}
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,commit_point_reached,scheduled_at,created_at,updated_at) VALUES('p','v1','banned','youtube','NEEDS_HUMAN',1,'2027-03-04T09:00:00Z','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`)
	for _, force := range []bool{false, true} {
		if _, err := f.ManualRetry(ctx, "publication", "p", force, decided); err == nil {
			t.Errorf("force %v: the post was rewritten", force)
		}
	}
	if taken, err := f.HasActivePublicationForAccount(ctx, "v1", "banned"); err != nil || !taken {
		t.Fatal("the autopilot would plan the same video there again", err)
	}
	if taken, err := f.HasActivePublicationForAccount(ctx, "v1", "good"); err != nil || taken {
		t.Fatal("the other channel is closed for no reason", err)
	}
}

// The refused container of Meta never becomes ready: a repeat by either way starts a new one.
func TestARepeatForgetsTheRefusedContainer(t *testing.T) {
	ctx, f := context.Background(), newDecisionFarm(t)
	f.exec(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES('m',?1,'instagram','@m','official_api','ACTIVE',?2,?2)`, f.brand, FormatTime(decided))
	f.exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,commit_point_reached,scheduled_at,created_at,updated_at) VALUES('p','v1','m','instagram','NEEDS_HUMAN',1,'2027-03-04T09:00:00Z','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`)
	f.exec(`INSERT INTO meta_containers(publication_id,container_id,status,created_at,updated_at) VALUES('p','c','ERROR','2027-01-01T00:00:00Z','2027-01-01T00:00:00Z')`)
	if _, err := f.ManualRetry(ctx, "publication", "p", true, decided); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := f.GetMetaContainer(ctx, "p"); ok || err != nil {
		t.Fatal("the next try would only read the old refusal", err)
	}
}
