package db

import (
	"context"
	"fmt"
	"testing"
	"time"

	"farms/internal/monetize"
)

func TestPolicyInheritanceAndRotationSlots(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := s.CreateTopic(ctx, b.ID, "GTA 6", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	brand := monetize.Policy{Preset: monetize.Rewards70, CTA: monetize.CTAAlways, Approve: monetize.ApproveQC}
	if err := s.SetBrandPolicy(ctx, b.ID, brand, now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTopicPolicy(ctx, topic.ID, monetize.Policy{CTA: monetize.CTARatio}); err != nil {
		t.Fatal(err)
	}
	p, err := s.PolicyFor(ctx, b.ID, topic.ID)
	if err != nil || p.Policy != (monetize.Policy{Preset: monetize.Rewards70, CTA: monetize.CTARatio, Approve: monetize.ApproveQC}) {
		t.Fatal(p, err)
	}
	if err := s.SetTopicPolicy(ctx, topic.ID, monetize.Policy{}); err != nil {
		t.Fatal(err)
	}
	if p, err = s.PolicyFor(ctx, b.ID, topic.ID); err != nil || p.Policy != brand {
		t.Fatal("an empty override must inherit", p, err)
	}
	stored, err := s.GetBrandByID(ctx, b.ID)
	if err != nil || !stored.AutoApprove {
		t.Fatal("the original flag must follow the policy", err)
	}
	if s.SetBrandPolicy(ctx, b.ID, monetize.Policy{CTA: monetize.CTARatio}, now) == nil || s.SetTopicPolicy(ctx, topic.ID, monetize.Policy{Preset: "90s"}) == nil ||
		s.SetBrandPolicy(ctx, "missing", brand, now) == nil {
		t.Fatal("invalid settings accepted")
	}

	// Every script takes its own slot. A repeated slot rolls back the whole script.
	cta := VideoCTA{Rotate: true, Slot: 0}
	first, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Rewards70, CTA: cta}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Short40, CTA: cta}, now); err == nil {
		t.Fatal("slot used twice")
	}
	paid := VideoCTA{Rotate: true, Slot: 1, Applied: true, Offer: "https://example.com", Platform: "tiktok", Campaign: "gta-6"}
	second, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Short40, CTA: paid}, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.GetVariantView(ctx, second.ID)
	if want := "https://example.com?utm_source=tiktok&utm_campaign=gta-6&utm_content=" + second.ID; err != nil || !v.CTAApplied || v.OfferURL != want {
		t.Fatal(v.OfferURL, err)
	}
	if p, err = s.PolicyFor(ctx, b.ID, topic.ID); err != nil || p.Slot != 2 {
		t.Fatal(p.Slot, err)
	}
	// Neither script has passed QC yet, so persisted brands.cta_slot must still be 0.
	var rawSlot int
	if err := s.Reader().QueryRow("SELECT cta_slot FROM brands WHERE id=?", b.ID).Scan(&rawSlot); err != nil || rawSlot != 0 {
		t.Fatalf("expected persisted cta_slot=0 before QC, got %d err=%v", rawSlot, err)
	}
	if preset, err := s.VariantPreset(ctx, first.ID); err != nil || preset.ID != monetize.Rewards70 {
		t.Fatal(preset, err)
	}
	var n int
	if err := s.Reader().QueryRow("SELECT count(*) FROM variants").Scan(&n); err != nil || n != 2 {
		t.Fatal("the rejected script left a variant", n, err)
	}
}

func TestQCGatedCTASlotCounting(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := s.CreateTopic(ctx, b.ID, "GTA 6", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	vFail, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Short40, CTA: VideoCTA{Rotate: true, Slot: 0}}, now)
	if err != nil {
		t.Fatal(err)
	}
	vPass, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Short40, CTA: VideoCTA{Rotate: true, Slot: 1}}, now)
	if err != nil {
		t.Fatal(err)
	}
	vOrganic, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: "{}", Preset: monetize.Short40, CTA: VideoCTA{Rotate: false}}, now)
	if err != nil {
		t.Fatal(err)
	}

	// PolicyFor must count both in-flight rotating variants (0+2=2).
	if p, err := s.PolicyFor(ctx, b.ID, topic.ID); err != nil || p.Slot != 2 {
		t.Fatalf("expected effective slot 2 while 2 variants in-flight, got %d err=%v", p.Slot, err)
	}

	for _, id := range []string{vFail.ID, vPass.ID, vOrganic.ID} {
		if _, err := s.Writer().Exec("UPDATE variants SET status='VALIDATING' WHERE id=?", id); err != nil {
			t.Fatal(err)
		}
	}

	// QC FAILED must not increment brands.cta_slot and frees the in-flight reservation.
	if _, err := s.CompleteVariantQC(ctx, vFail.ID, QCFailed, true, `{"reasons":["black"]}`, 40, now); err != nil {
		t.Fatal(err)
	}
	var rawSlot, counted int
	if err := s.Reader().QueryRow("SELECT cta_slot FROM brands WHERE id=?", b.ID).Scan(&rawSlot); err != nil || rawSlot != 0 {
		t.Fatalf("QC FAILED incremented cta_slot to %d err=%v", rawSlot, err)
	}
	if err := s.Reader().QueryRow("SELECT cta_slot_counted FROM variants WHERE id=?", vFail.ID).Scan(&counted); err != nil || counted != 0 {
		t.Fatalf("QC FAILED set cta_slot_counted=%d err=%v", counted, err)
	}
	if p, err := s.PolicyFor(ctx, b.ID, topic.ID); err != nil || p.Slot != 1 {
		t.Fatalf("expected slot 1 after vFail freed, got %d err=%v", p.Slot, err)
	}

	// Non-rotating variant passing QC must not increment brands.cta_slot.
	if _, err := s.CompleteVariantQC(ctx, vOrganic.ID, QCPassed, true, `{}`, 40, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Reader().QueryRow("SELECT cta_slot FROM brands WHERE id=?", b.ID).Scan(&rawSlot); err != nil || rawSlot != 0 {
		t.Fatalf("organic variant incremented cta_slot to %d err=%v", rawSlot, err)
	}

	// Rotating variant passing QC atomically increments brands.cta_slot once and sets cta_slot_counted=1.
	if _, err := s.CompleteVariantQC(ctx, vPass.ID, QCPassed, true, `{}`, 40, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Reader().QueryRow("SELECT cta_slot FROM brands WHERE id=?", b.ID).Scan(&rawSlot); err != nil || rawSlot != 1 {
		t.Fatalf("expected cta_slot=1 after QCPassed, got %d err=%v", rawSlot, err)
	}
	if err := s.Reader().QueryRow("SELECT cta_slot_counted FROM variants WHERE id=?", vPass.ID).Scan(&counted); err != nil || counted != 1 {
		t.Fatalf("expected cta_slot_counted=1 after QCPassed, got %d err=%v", counted, err)
	}
	if p, err := s.PolicyFor(ctx, b.ID, topic.ID); err != nil || p.Slot != 1 {
		t.Fatalf("expected effective slot 1 after vPass counted, got %d err=%v", p.Slot, err)
	}

	// Re-passing QC on an already counted variant must remain idempotent.
	if _, err := s.Writer().Exec("UPDATE variants SET status='VALIDATING' WHERE id=?", vPass.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompleteVariantQC(ctx, vPass.ID, QCPassed, true, `{}`, 40, now); err != nil {
		t.Fatal(err)
	}
	if err := s.Reader().QueryRow("SELECT cta_slot FROM brands WHERE id=?", b.ID).Scan(&rawSlot); err != nil || rawSlot != 1 {
		t.Fatalf("expected idempotent cta_slot=1, got %d err=%v", rawSlot, err)
	}
}

func TestQualityVerdictDecidesTheQueue(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := s.CreateTopic(ctx, b.ID, "GTA 6", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		verdict string
		approve bool
		want    string
	}{
		{QCPassed, true, "READY"},
		{QCPassed, false, "REVIEW_BUFFER"},
		{QCFailed, true, "REVIEW_BUFFER"},
		{QCFailed, false, "REVIEW_BUFFER"},
	} {
		v, err := s.CreateTopicVideo(ctx, topic, "", "{}", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CompleteVariantQC(ctx, v.ID, tc.verdict, tc.approve, "{}", 40, now); err == nil {
			t.Fatal("a video outside VALIDATING got a verdict")
		}
		if _, err := s.Writer().Exec("UPDATE variants SET status='VALIDATING' WHERE id=?", v.ID); err != nil {
			t.Fatal(err)
		}
		report := fmt.Sprintf(`{"reasons":["n%d"]}`, i)
		got, err := s.CompleteVariantQC(ctx, v.ID, tc.verdict, tc.approve, report, 41.5, now)
		view, vErr := s.GetVariantView(ctx, v.ID)
		if err != nil || vErr != nil || got != tc.want || view.Status != tc.want || view.QCStatus != tc.verdict || view.QCReport != report || *view.DurationSec != 41.5 {
			t.Fatal(i, got, view, err, vErr)
		}
	}
}
