package db

import (
	"context"
	"strings"
	"testing"
)

func TestCloneShareReportScenarios(t *testing.T) {
	t.Run("empty window", func(t *testing.T) {
		r := BuildCloneShareReport(14, nil, nil)
		if r.WindowDays != 14 || r.Total != 0 || r.Leaders != 0 || r.Replicas != 0 || r.Pulse != 0 {
			t.Fatalf("unexpected empty report: %+v", r)
		}
		if r.TargetLeadersPct != 70 || r.TargetReplicasPct != 20 || r.TargetPulsePct != 10 {
			t.Fatalf("unexpected targets: %+v", r)
		}
		if r.DriftWarning != "" {
			t.Fatalf("empty window must not warn: %q", r.DriftWarning)
		}
	})

	t.Run("balanced 70/20/10", func(t *testing.T) {
		counts := []AccountShareCount{
			{AccountID: "leader", Total: 9, Replicas: 2},
			{AccountID: "pulse", Total: 1, Replicas: 0},
		}
		r := BuildCloneShareReport(14, counts, map[string]bool{"leader": true})
		if r.Total != 10 || r.Leaders != 7 || r.Replicas != 2 || r.Pulse != 1 {
			t.Fatalf("unexpected counts: %+v", r)
		}
		if r.LeadersPct != 70 || r.ReplicasPct != 20 || r.PulsePct != 10 {
			t.Fatalf("unexpected pcts: %+v", r)
		}
		if r.DriftWarning != "" {
			t.Fatalf("balanced share must not warn: %q", r.DriftWarning)
		}
	})

	t.Run("drift at 0% replicas", func(t *testing.T) {
		counts := []AccountShareCount{
			{AccountID: "leader", Total: 8, Replicas: 0},
			{AccountID: "pulse", Total: 2, Replicas: 0},
		}
		r := BuildCloneShareReport(14, counts, map[string]bool{"leader": true})
		if r.ReplicasPct != 0 || r.DriftWarning == "" || !strings.Contains(r.DriftWarning, "0.0%") {
			t.Fatalf("expected drift warning for 0%% replicas, got %+v", r)
		}
	})

	t.Run("drift at 50% replicas", func(t *testing.T) {
		counts := []AccountShareCount{
			{AccountID: "leader", Total: 10, Replicas: 5},
		}
		r := BuildCloneShareReport(14, counts, map[string]bool{"leader": true})
		if r.ReplicasPct != 50 || r.DriftWarning == "" || !strings.Contains(r.DriftWarning, "50.0%") {
			t.Fatalf("expected drift warning for 50%% replicas, got %+v", r)
		}
	})
}

func TestPublishedShareCountsSQL(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	inWin := FormatTime(now.AddDate(0, 0, -2))
	outWin := FormatTime(now.AddDate(0, 0, -20))

	execSeed(t, s, `INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at)
 VALUES('brand_de','berlin','Berlin','tech','de-DE','DE',?1,?1)`, inWin)
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,region_code,created_at,updated_at)
 VALUES('acct_ban','brand_de','tiktok','@ban','manual_outbox','BANNED','manual_outbox','DE',?1,?1),
       ('acct_no_geo','brand_de','instagram','@nogeo','manual_outbox','ACTIVE','manual_outbox',NULL,?1,?1)`, inWin)

	// pub_uk inside window (organic), pub_rep inside window (replicated DRAFT_UPLOADED), pub_old outside window
	execSeed(t, s, `UPDATE publications SET status='PUBLISHED', published_at=?, updated_at=? WHERE id='pub_uk'`, inWin, inWin)
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES('clip_rep','source_uk',40000,70000,'topic_autopilot','READY',?1,?1),
       ('clip_old','source_uk',80000,110000,'topic_autopilot','READY',?1,?1)`, inWin)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at)
 VALUES('var_rep','clip_rep','brand_de','topic_autopilot','de-DE','READY',?1,?1),
       ('var_old','clip_old','brand_uk','topic_autopilot','en-GB','READY',?1,?1)`, inWin)
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,published_at,status,created_at,updated_at)
 VALUES('pub_rep','var_rep','acct_uk','youtube',?1,?1,'DRAFT_UPLOADED',?1,?1),
       ('pub_old','var_old','acct_uk','youtube',?2,?2,'PUBLISHED',?2,?2),
       ('pub_ban','var_old','acct_ban','tiktok',?1,?1,'PUBLISHED',?1,?1),
       ('pub_no_geo','var_old','acct_no_geo','instagram',?1,?1,'PUBLISHED',?1,?1)`, inWin, outWin)
	execSeed(t, s, `INSERT INTO variant_replications(id,source_publication_id,source_variant_id,target_brand_id,target_variant_id,target_language,status,created_at,updated_at)
 VALUES('rep_1','pub_uk','var_uk','brand_de','var_rep','de-DE','CREATED',?1,?1)`, inWin)

	counts, err := s.PublishedShareCounts(ctx, now, 14)
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != 1 || counts[0].AccountID != "acct_uk" || counts[0].Total != 2 || counts[0].Replicas != 1 {
		t.Fatalf("unexpected share counts: %+v", counts)
	}
}

func TestPriorityQueueInvariantAndReviewSeparation(t *testing.T) {
	s, now := geoSetup(t)
	ctx := context.Background()
	ts := FormatTime(now)

	// One active donor source (unlinked -> P3) + one topic source (excluded).
	execSeed(t, s, `INSERT INTO sources(id,url,origin_platform,external_id,title,status,created_at,updated_at)
 VALUES('src_donor','https://yt/donor','youtube','ext_d','Donor Talk','PENDING',?1,?1),
       ('src_topic','topic://ai','topic','ext_t','Topic Item','PENDING',?1,?1)`, ts)
	// One active production variant (no eligible dest -> P4), one hold variant, one review variant.
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
 VALUES('clip_prod','source_uk',40000,70000,'topic_autopilot','READY',?1,?1),
       ('clip_hold','source_uk',80000,110000,'topic_autopilot','READY',?1,?1),
       ('clip_rev','source_uk',120000,150000,'topic_autopilot','READY',?1,?1)`, ts)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,storyboard_hold,created_at,updated_at)
 VALUES('var_prod','clip_prod','brand_uk','topic_autopilot','en-GB','PENDING',0,?1,?1),
       ('var_hold','clip_hold','brand_uk','topic_autopilot','en-GB','PENDING',1,?1,?1),
       ('var_rev','clip_rev','brand_uk','topic_autopilot','en-GB','REVIEW_BUFFER',1,?1,?1)`, ts)
	// pub_uk is already SCHEDULED (P3). Add EXPORTED and ACTION_REQUIRED publications -> ReviewCount only.
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
 VALUES('pub_exp','var_prod','acct_uk','youtube',?1,'EXPORTED',?1,?1),
       ('pub_act','var_hold','acct_uk','youtube',?1,'ACTION_REQUIRED',?1,?1)`, ts)

	snap, err := s.PriorityQueue(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	prioSum := snap.Counts["P1"] + snap.Counts["P2"] + snap.Counts["P3"] + snap.Counts["P4"]
	breakSum := snap.Breakdown["sources"] + snap.Breakdown["produce"] + snap.Breakdown["publish"]
	if snap.Total != prioSum || snap.Total != breakSum {
		t.Fatalf("invariant broken: total=%d prio=%d breakdown=%d snap=%+v", snap.Total, prioSum, breakSum, snap)
	}
	if snap.Breakdown["sources"] != 1 || snap.Breakdown["produce"] != 1 || snap.Breakdown["publish"] != 1 {
		t.Fatalf("unexpected breakdown: %+v", snap.Breakdown)
	}
	// var_hold + var_rev (2 variants, no double count) + pub_exp + pub_act (2 publications) = 4
	if snap.ReviewCount != 4 {
		t.Fatalf("expected review_count=4 separate from total=%d, got %d", snap.Total, snap.ReviewCount)
	}
}
