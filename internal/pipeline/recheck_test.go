package pipeline

import (
	"context"
	"os"
	"slices"
	"testing"

	"farms/internal/staging"
	"farms/internal/verdict"
)

// A video whose reviewer was away is looked at once more when the owner asks. The same file gets a new answer and
// nothing else is made: no text, no voice, no montage.
func TestRecheckAnswersAboutTheSameFile(t *testing.T) {
	m := newWriterMock()
	f := textFarm(t, m)
	id := f.hosted(t, staging.Hosted)
	model := f.LLM
	f.LLM = nil
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, d, _ := f.decided(t, id)
	if d.State != verdict.Unchecked || v.Status != "REVIEW_BUFFER" {
		t.Fatal(v.Status, d.State)
	}
	before, _ := os.Stat(*v.VideoPath)
	f.LLM = model
	voices, calls := f.voices(t, id), len(f.prompts)
	if err := f.recheck(context.Background(), "again", v.Variant); err != nil {
		t.Fatal(err)
	}
	v, d, _ = f.decided(t, id)
	after, err := os.Stat(*v.VideoPath)
	if err != nil || d.State != verdict.Ready || v.Status != "REVIEW_BUFFER" || !after.ModTime().Equal(before.ModTime()) || f.voices(t, id) != voices || len(f.prompts) != calls+1 {
		t.Fatalf("%s %s, %d requests, %v", v.Status, d.State, len(f.prompts)-calls, err)
	}
	view, err := OpenReview(context.Background(), f.Store, v)
	if err != nil || view.Stale != "" || view.ID != d.ID || len(view.History) != 2 || view.History[0].NewFile || len(view.History[0].Gone) == 0 || view.Left != 2 || view.Revision == "" || !view.Story {
		t.Fatalf("%+v %v", view, err)
	}
	if err := os.WriteFile(*v.VideoPath, []byte("another film"), 0o600); err != nil {
		t.Fatal(err)
	}
	if view, err = OpenReview(context.Background(), f.Store, v); err != nil || view.Stale == "" {
		t.Fatal("another file has the old answer", err)
	}
}

// Asking again never repairs: a bad picture is reported and the attempts stay for the farm.
func TestRecheckNeverRepairs(t *testing.T) {
	f := textFarm(t, newWriterMock())
	id := f.hosted(t, staging.Hosted)
	f.ownerAllows(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, d, _ := f.decided(t, id)
	if v.Status != "READY" {
		t.Fatal(v.Status, d.State)
	}
	finals(t, badLook(6, "card"))
	if err := f.recheck(context.Background(), "again", v.Variant); err != nil {
		t.Fatal(err)
	}
	v, d, r := f.decided(t, id)
	if v.Status != "REVIEW_BUFFER" || d.State == verdict.Ready || !slices.Contains(append(codes(r, verdict.Must), codes(r, verdict.Block)...), "card") || len(repairsOf(v.Variant).Repairs) != 0 {
		t.Fatalf("%s %+v", v.Status, r.Findings)
	}
}
