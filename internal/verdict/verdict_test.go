package verdict

import (
	"slices"
	"testing"
)

func TestWeights(t *testing.T) {
	sum := 0
	for _, c := range Criteria {
		sum += c.Weight
	}
	if sum != 100 {
		t.Fatal(sum)
	}
}

func TestBounds(t *testing.T) {
	for _, c := range []struct {
		best              int
		blocked, complete bool
		want              string
	}{
		{49, false, true, Stop}, {50, false, true, Review}, {69, false, true, Review}, {70, false, true, Fix},
		{84, false, true, Fix}, {85, false, true, Ready}, {100, false, true, Ready},
		{99, true, true, Stop}, {100, false, false, Unchecked}, {84, false, false, Fix}, {49, false, false, Stop},
	} {
		if got := stateOf(c.best, c.blocked, false, c.complete); got != c.want {
			t.Errorf("%d blocked=%v complete=%v: %s, want %s", c.best, c.blocked, c.complete, got, c.want)
		}
	}
}

func TestJudge(t *testing.T) {
	if v := Judge(nil); v.State != Ready || v.Score != 100 || v.Checked != 100 || len(v.Marks) != 9 {
		t.Fatalf("%+v", v)
	}
	// One critical reason in the smallest criterion leaves 95 points and still stops the video.
	if v := Judge([]Finding{{Code: "lost_line", Criterion: Captions, Level: Block}}); v.State != Stop || v.Score != 95 {
		t.Fatalf("%+v", v)
	}
	// One serious open reason is a repair, however high the score is.
	if v := Judge([]Finding{{Code: "wide", Criterion: Captions, Level: Must, Scene: 12}}); v.State != Fix || v.Score != 97 || v.Keys()[0] != "wide:12" {
		t.Fatalf("%+v", v)
	}
	// A missing check is no zero, no success and no fault.
	v := Judge([]Finding{{Code: "no_critic", Criterion: Logic, Level: Unknown}})
	if v.State != Unchecked || v.Score != 85 || v.Checked != 85 || v.Marks[1].Checked || len(v.Repairs()) != 0 {
		t.Fatalf("%+v", v)
	}
	// Known faults of a criterion count although another check of it is missing.
	v = Judge([]Finding{{Criterion: Facts, Level: Block}, {Criterion: Facts, Level: Unknown}})
	if v.State != Stop || v.Score != 80 || v.Checked != 80 {
		t.Fatalf("%+v", v)
	}
	if v = Judge([]Finding{{Criterion: Hook, Level: Must}, {Criterion: Hook, Level: Must}, {Criterion: Hook, Level: Must}}); v.Score != 85 {
		t.Fatalf("a criterion cannot cost more than its weight: %+v", v)
	}
}

func TestRepairs(t *testing.T) {
	card := Finding{Code: "graphic", Criterion: Facts, Level: Block, Scene: 2, Action: Redraw}
	v := Judge([]Finding{card, {Code: "fast", Criterion: Captions, Level: Note}})
	if got := v.Repairs(); len(got) != 1 || got[0].Scene != 2 {
		t.Fatalf("%+v", got)
	}
	if got := Judge([]Finding{card, {Code: "no_answer", Criterion: Answer, Level: Must}}).Repairs(); got != nil {
		t.Fatal("a reason for a person must not be hidden by a repair", got)
	}
	weak := []Finding{card, {Criterion: Shots, Level: Block, Action: Reshoot}}
	if got := Judge(weak).Repairs(); got != nil {
		t.Fatal("a weak video goes to a person", got)
	}
	before := v.Keys()
	if !slices.Equal(before, []string{"graphic:2"}) || Better(before, v) || !Better(before, Judge(nil)) {
		t.Fatal(before)
	}
	if Better(before, Judge([]Finding{{Code: "other", Criterion: Shots, Level: Must}})) {
		t.Fatal("a new fault is no progress")
	}
}
