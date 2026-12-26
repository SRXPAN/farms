package pipeline

import (
	"slices"
	"testing"
)

func TestImprovePicks(t *testing.T) {
	for name, c := range map[string]struct {
		picks []int
		rows  [][]float64
		want  []int
	}{
		"near tie keeps the script choice": {[]int{0, 1}, [][]float64{{.25, .20, .27}, {.20, .25, .26}}, []int{0, 1}},
		"clearly better unused shot":       {[]int{0, 1}, [][]float64{{.25, .20, .20}, {.20, .20, .28}}, []int{0, 2}},
		"swap of two scenes":               {[]int{0, 1}, [][]float64{{.20, .30}, {.30, .20}}, []int{1, 0}},
		"one shot is never used twice":     {[]int{0, 1}, [][]float64{{.10, .10, .30}, {.10, .10, .25}}, []int{2, 1}},
		"fixed scene stays":                {[]int{0, 1}, [][]float64{nil, {.40, .10, .30}}, []int{0, 2}},
	} {
		if got := improvePicks(slices.Clone(c.picks), c.rows); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestWeakestFrameJudgesTheWholeShot(t *testing.T) {
	if got := weakestFrame([]float64{.3, .25, .1, .2}, []int{0, 0, 0, 1}, 2); !slices.Equal(got, []float64{.1, .2}) {
		t.Fatal(got)
	}
}
