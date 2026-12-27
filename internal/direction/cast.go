package direction

import (
	"cmp"
	"math"
	"slices"
)

const (
	// Reserve is how much more material than speech a scene should have, so that a changed voice or one
	// rejected shot does not stop the montage.
	Reserve = 1.5
	// maxSpare keeps one long scene from taking the whole library.
	maxSpare = 8
)

// Slot is one scene in front of the shots: its length and a verdict for every shot.
type Slot struct {
	Sec   float64
	Fixed int // the shot of the author, -1 without one
	Row   []Verdict
}

// Part is what a scene got. Main is -1 when nothing fits.
type Part struct {
	Main  int
	Spare []int
	Have  float64 // seconds of footage that belong to this scene only
}

// Cast gives every scene its own shots. First as many scenes as possible get a fitting shot, then better
// pictures replace weaker ones, then the longest shortages are filled. A shot is never given twice.
func Cast(slots []Slot, ms []int64) []Part {
	out := make([]Part, len(slots))
	owner := make([]int, len(ms)) // shot -> scene + 1
	for i := range out {
		out[i].Main = -1
		if f := slots[i].Fixed; f >= 0 && owner[f] == 0 {
			out[i].Main, owner[f] = f, i+1
		}
	}
	fixed := func(i int) bool { return slots[i].Fixed >= 0 && out[i].Main == slots[i].Fixed }
	for _, state := range []string{Fits, Doubt} {
		var try func(i int, seen []bool) bool
		try = func(i int, seen []bool) bool {
			for _, j := range ranked(slots[i].Row, state) {
				if seen[j] || owner[j] > 0 && fixed(owner[j]-1) {
					continue
				}
				seen[j] = true
				if owner[j] == 0 || try(owner[j]-1, seen) {
					out[i].Main, owner[j] = j, i+1
					return true
				}
			}
			return false
		}
		for i := range slots {
			if out[i].Main < 0 {
				try(i, make([]bool, len(ms)))
			}
		}
	}
	improve(slots, out, owner, fixed)
	for i := range out {
		if out[i].Main >= 0 {
			out[i].Have = float64(ms[out[i].Main]) / 1000
		}
	}
	for {
		at, worst := -1, Reserve
		for i, p := range out {
			if p.Main < 0 || len(p.Spare) >= maxSpare || slots[i].Sec <= 0 {
				continue
			}
			if share := p.Have / slots[i].Sec; share < worst-1e-9 && free(slots[i].Row, owner) >= 0 {
				at, worst = i, share
			}
		}
		if at < 0 {
			return out
		}
		j := free(slots[at].Row, owner)
		owner[j] = at + 1
		out[at].Spare = append(out[at].Spare, j)
		out[at].Have += float64(ms[j]) / 1000
	}
}

// ranked lists the shots of a state, for doubts together with the good ones, best first.
func ranked(row []Verdict, state string) []int {
	var out []int
	for j, v := range row {
		if v.State == Fits || state == Doubt && v.State == Doubt {
			out = append(out, j)
		}
	}
	slices.SortStableFunc(out, func(a, b int) int { return cmp.Compare(row[b].Rank, row[a].Rank) })
	return out
}

func free(row []Verdict, owner []int) int {
	for _, j := range ranked(row, Fits) {
		if owner[j] == 0 {
			return j
		}
	}
	return -1
}

// improve takes the best single replacement or exchange until none is worth it.
func improve(slots []Slot, out []Part, owner []int, fixed func(int) bool) {
	rank := func(i, j int) float64 {
		if v := slots[i].Row[j]; v.State != Reject {
			return v.Rank
		}
		return math.Inf(-1)
	}
	for range 4 * len(slots) {
		best, a, b, shot := Gain, -1, -1, -1
		for i := range out {
			if out[i].Main < 0 || fixed(i) {
				continue
			}
			for j := range owner {
				if gain := rank(i, j) - rank(i, out[i].Main); owner[j] == 0 && gain > best {
					best, a, b, shot = gain, i, -1, j
				}
			}
			for k := i + 1; k < len(out); k++ {
				if out[k].Main < 0 || fixed(k) {
					continue
				}
				if gain := rank(i, out[k].Main) + rank(k, out[i].Main) - rank(i, out[i].Main) - rank(k, out[k].Main); gain > best {
					best, a, b = gain, i, k
				}
			}
		}
		if a < 0 {
			return
		}
		if b >= 0 {
			out[a].Main, out[b].Main = out[b].Main, out[a].Main
			owner[out[a].Main], owner[out[b].Main] = a+1, b+1
		} else {
			owner[out[a].Main], owner[shot], out[a].Main = 0, a+1, shot
		}
	}
}

// Stock compares the seconds of a library with the length of a video.
type Stock struct {
	Target     float64 `json:"target_sec"`
	Clean      float64 `json:"clean_sec"` // may be used at all
	Fresh      float64 `json:"fresh_sec"` // never shown in a video
	ShortClean float64 `json:"short_clean_sec"`
	ShortFresh float64 `json:"short_fresh_sec"`
	ToReserve  float64 `json:"to_reserve_sec"` // to have one and a half lengths
}

func Count(target, clean, fresh float64) Stock {
	less := func(want, have float64) float64 { return round(max(0, want-have)) }
	return Stock{Target: round(target), Clean: round(clean), Fresh: round(fresh), ShortClean: less(target, clean),
		ShortFresh: less(target, fresh), ToReserve: less(target*Reserve, clean)}
}

func round(x float64) float64 { return math.Round(x*10) / 10 }
