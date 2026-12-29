package db

import (
	"context"
	"testing"
	"time"
)

func TestQCRebuildLeaseAndLimit(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := s.CreateTopic(ctx, b.ID, "One repair", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.CreateTopicVideo(ctx, topic, "test", "{}", now)
	if err != nil {
		t.Fatal(err)
	}
	validate := func() {
		t.Helper()
		if ok, err := s.ClaimJob(ctx, TableVariants, v.ID, "MUTATED", "RENDERING", "worker", now); err != nil || !ok {
			t.Fatal(err, ok)
		}
		if err := s.SaveVariantRender(ctx, v.ID, "v.mp4", "c", 38, now); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.ClaimJob(ctx, TableVariants, v.ID, "RENDERED", "VALIDATING", "worker", now); err != nil || !ok {
			t.Fatal(err, ok)
		}
	}
	queue := func(boot string, want bool) {
		t.Helper()
		if ok, err := s.QueueQCRebuild(ctx, v.ID, boot, "{}", `{"reasons":["opening"]}`, now, QCRepair{Rejected: []string{"shot_bad"}}); err != nil || ok != want {
			t.Fatal(err, ok)
		}
	}
	validate()
	queue("worker", false)
	if err := s.SetQCAutoRetry(ctx, b.ID, true, now); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.QueueQCRebuild(ctx, v.ID, "stale", "{}", "{}", now, QCRepair{}); err != errVariantState || ok {
		t.Fatal(err, ok)
	}
	execSeed(t, s, `UPDATE variants SET qc_report='{"returned":true}'`)
	queue("worker", false) // a person has chosen this film
	execSeed(t, s, "UPDATE variants SET qc_report='{}'")
	queue("worker", true)
	if ok, err := s.QueueQCRebuild(ctx, v.ID, "worker", "{}", "{}", now, QCRepair{}); err != errVariantState || ok {
		t.Fatal(err, ok)
	}
	view, err := s.GetVariantView(ctx, v.ID)
	if err != nil || view.Status != "MUTATED" || view.QCStatus != QCPending || view.VideoPath != nil || view.CoverPath != nil || view.PubID != "" {
		t.Fatal(err, view)
	}
	if _, err := s.CompleteVariantQC(ctx, v.ID, QCPassed, true, "{}", 38, now); err == nil {
		t.Fatal("accepted obsolete QC")
	}
	validate()
	queue("worker", true)
	validate()
	queue("worker", false)
	if status, err := s.CompleteVariantQC(ctx, v.ID, QCFailed, true, "{}", 38, now); err != nil || status != "REVIEW_BUFFER" {
		t.Fatal(err, status)
	}
}
