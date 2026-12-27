package ab

import (
	"fmt"
	"testing"
)

func sample(n int, group, voice, pace string, value func(int) float64) (out []Video) {
	for i := range n {
		out = append(out, Video{group, map[string]string{"voice": voice, "pace": pace}, value(i)})
	}
	return out
}

func around(x float64) func(int) float64 {
	return func(i int) float64 { return x * (0.8 + 0.05*float64(i%9)) }
}

func TestCompareNeedsEnoughEqualVideos(t *testing.T) {
	traits := []string{"voice", "pace"}
	for _, c := range []struct {
		name   string
		videos []Video
		state  string
	}{
		{"nine is not enough", append(sample(9, "g", "a", "calm", around(100)), sample(30, "g", "b", "calm", around(900))...), Few},
		{"clear difference", append(sample(10, "g", "a", "calm", around(100)), sample(10, "g", "b", "calm", around(900))...), Better},
		{"same results", append(sample(20, "g", "a", "calm", around(100)), sample(20, "g", "b", "calm", around(103))...), Even},
		{"one hit decides nothing", append(sample(12, "g", "a", "calm", around(100)), sample(12, "g", "b", "calm", func(i int) float64 {
			if i == 0 {
				return 1e6
			}
			return around(100)(i)
		})...), Even},
	} {
		var got *Result
		for _, r := range Compare(c.videos, traits, true) {
			if r.Trait == "voice" {
				got = &r
			}
		}
		if got == nil || got.State != c.state {
			t.Errorf("%s: %+v", c.name, got)
			continue
		}
		if (got.State == Few) != (got.Diff == nil) || got.State == Better && (*got.Low <= 0 || got.B.Value != "b") {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

func TestCompareNeverMixesTraitsOrGroups(t *testing.T) {
	// The voice changes together with the pace: nobody can say which of the two has worked.
	mixed := append(sample(20, "g", "a", "calm", around(100)), sample(20, "g", "b", "fast", around(900))...)
	if got := Compare(mixed, []string{"voice", "pace"}, true); len(got) != 0 {
		t.Fatal(got)
	}
	var apart []Video
	for i := range 2 {
		apart = append(apart, sample(20, fmt.Sprint(i), []string{"a", "b"}[i], "calm", around(100))...)
	}
	if got := Compare(apart, []string{"voice"}, true); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestPlainUnitsKeepTheirSign(t *testing.T) {
	got := Compare(append(sample(10, "g", "a", "calm", around(40)), sample(10, "g", "b", "calm", around(80))...), []string{"voice"}, false)
	if len(got) != 1 || got[0].State != Better || *got[0].Diff < 30 || *got[0].Diff > 50 {
		t.Fatalf("%+v", got)
	}
}
