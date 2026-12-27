// Package ab compares published videos. It changes one trait at a time and says «unknown» until the difference is
// larger than chance. It starts no experiment and changes no setting.
package ab

import (
	"cmp"
	"maps"
	"math"
	"slices"
)

// MinSample is how many videos every side needs before anything is said about it.
const MinSample = 10

// spread is the two-sided 99 % Student quantile of nine degrees of freedom, the smallest sample allowed here. Larger
// samples keep it: several traits are looked at together and the table is opened again and again.
const spread = 3.25

// Video is one published video at one age. Group holds what must be the same on both sides besides the traits:
// the channel's platform, the brand and the genre.
type Video struct {
	Group  string
	Traits map[string]string
	Value  float64
}

// The answers of a comparison.
const (
	Few    = "few"    // not enough videos that differ in this trait only
	Even   = "even"   // enough videos, the difference may be chance
	Better = "better" // side B is better than side A
)

// Side is one value of a trait.
type Side struct {
	Value string  `json:"value"`
	N     int     `json:"n"`
	Mean  float64 `json:"mean"`
}

// Result is one honest comparison: both sides are the same in everything but the trait.
type Result struct {
	Group string `json:"group"`
	Trait string `json:"trait"`
	A     Side   `json:"a"`
	B     Side   `json:"b"` // the better mean
	State string `json:"state"`
	// Difference of B to A with its bounds: a share for counts, plain units otherwise. Nil while there are few videos.
	Diff *float64 `json:"diff"`
	Low  *float64 `json:"low"`
	High *float64 `json:"high"`
}

// Compare looks at every trait on its own. Videos are matched by all the other traits, and only the largest matched
// pair of values is shown: joining different pairs would mix the effect of other traits into the answer. Counts such
// as views are compared as ratios, because one hit must not decide for ten videos.
func Compare(videos []Video, traits []string, counts bool) []Result {
	out := []Result{}
	for _, trait := range traits {
		// group, then everything else that must match, then the value of the trait
		cells := map[string]map[string]map[string][]float64{}
		for _, v := range videos {
			rest := ""
			for _, t := range traits {
				if t != trait {
					rest += t + "=" + v.Traits[t] + "\x00"
				}
			}
			group := cells[v.Group]
			if group == nil {
				group = map[string]map[string][]float64{}
				cells[v.Group] = group
			}
			if group[rest] == nil {
				group[rest] = map[string][]float64{}
			}
			group[rest][v.Traits[trait]] = append(group[rest][v.Traits[trait]], v.Value)
		}
		for _, group := range slices.Sorted(maps.Keys(cells)) {
			var best *Result
			for _, rest := range slices.Sorted(maps.Keys(cells[group])) {
				if r, ok := largest(cells[group][rest], counts); ok && (best == nil || min(r.A.N, r.B.N) > min(best.A.N, best.B.N)) {
					best = &r
				}
			}
			if best != nil {
				best.Group, best.Trait = group, trait
				out = append(out, *best)
			}
		}
	}
	return out
}

// largest compares the two most used values of one matched set.
func largest(values map[string][]float64, counts bool) (Result, bool) {
	names := slices.Sorted(maps.Keys(values))
	if len(names) < 2 {
		return Result{}, false
	}
	slices.SortStableFunc(names, func(a, b string) int { return cmp.Compare(len(values[b]), len(values[a])) })
	return judge(names[0], values[names[0]], names[1], values[names[1]], counts), true
}

func judge(nameA string, a []float64, nameB string, b []float64, counts bool) Result {
	meanA, varA := moments(a, counts)
	meanB, varB := moments(b, counts)
	if meanA > meanB {
		nameA, nameB, a, b = nameB, nameA, b, a
		meanA, meanB, varA, varB = meanB, meanA, varB, varA
	}
	back := func(x float64) float64 {
		if counts {
			return math.Expm1(x)
		}
		return x
	}
	r := Result{A: Side{nameA, len(a), back(meanA)}, B: Side{nameB, len(b), back(meanB)}, State: Few}
	if min(len(a), len(b)) < MinSample {
		return r
	}
	diff := meanB - meanA
	wide := spread * math.Sqrt(varA/float64(len(a))+varB/float64(len(b)))
	low, high, middle := back(diff-wide), back(diff+wide), back(diff)
	r.Diff, r.Low, r.High, r.State = &middle, &low, &high, Even
	if diff-wide > 0 {
		r.State = Better
	}
	return r
}

func moments(values []float64, counts bool) (mean, variance float64) {
	scale := func(x float64) float64 {
		if counts {
			return math.Log1p(x)
		}
		return x
	}
	for _, x := range values {
		mean += scale(x)
	}
	mean /= float64(len(values))
	for _, x := range values {
		variance += (scale(x) - mean) * (scale(x) - mean)
	}
	if len(values) > 1 {
		variance /= float64(len(values) - 1)
	}
	return mean, variance
}
