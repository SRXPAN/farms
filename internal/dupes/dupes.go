// Package dupes finds copies among finished videos and long donor sources (OSS #9). It samples
// frames of each file, describes each frame and compares the sets, so a re-encoded or trimmed copy
// still matches. One run uses one method for every file, because descriptors of different methods
// cannot be compared. Report only: nothing is deleted, and audio is never used (topic shots are silent).
package dupes

import (
	"context"
	"math/bits"
	"sort"
)

// Item is one file to compare.
type Item struct {
	Kind string `json:"kind"` // video | source
	ID   string `json:"id"`
	Path string `json:"path"`
}

// Pair is a probable copy: Matches of Frames sampled frames have a near twin in the other file.
type Pair struct {
	A       Item `json:"a"`
	B       Item `json:"b"`
	Matches int  `json:"matches"`
	Frames  int  `json:"frames"`
}

// Method names the frame descriptor of a whole run.
type Method string

const (
	MethodSignature Method = "signature" // FFmpeg MPEG-7 video signature
	MethodDHash     Method = "dhash"     // 64-bit difference hash, for an FFmpeg without the filter

	signatureSymbols = 380
	minDistinct      = 4 // fewer different frames than this is a still picture, not evidence of a copy
)

// Frame is one descriptor. A signature has 380 ternary symbols: Hi marks symbol 2 and Lo symbol 0.
// A dHash uses only Hi[0].
type Frame struct {
	Hi, Lo [6]uint64
}

func (f Frame) distance(g Frame) int {
	n := 0
	for i := range f.Hi {
		n += bits.OnesCount64((f.Hi[i] ^ g.Hi[i]) | (f.Lo[i] ^ g.Lo[i]))
	}
	return n
}

// maxDistance is the difference under which two frames show the same picture.
func (m Method) maxDistance() int {
	if m == MethodSignature {
		return signatureSymbols / 4
	}
	return 10
}

// flat reports a frame without detail (black, one colour). Such frames look alike in any video.
func (m Method) flat(f Frame) bool {
	n := f.distance(Frame{})
	if m == MethodSignature {
		return n < signatureSymbols/10
	}
	return n == 0
}

// informative drops flat frames and returns nil when too little is left to compare.
func (m Method) informative(frames []Frame) []Frame {
	seen := map[Frame]bool{}
	var out []Frame
	for _, f := range frames {
		if !m.flat(f) {
			out = append(out, f)
			seen[f] = true
		}
	}
	if len(seen) < minDistinct {
		return nil
	}
	return out
}

// matches counts the frames of each side that have a near twin anywhere in the other one. The order
// is ignored, so a trimmed copy matches. The smaller count is returned.
func (m Method) matches(a, b []Frame) int {
	limit, inA := m.maxDistance(), 0
	hit := make([]bool, len(b))
	for _, x := range a {
		found := false
		for j, y := range b {
			if (!found || !hit[j]) && x.distance(y) <= limit {
				found, hit[j] = true, true
			}
		}
		if found {
			inA++
		}
	}
	inB := 0
	for _, h := range hit {
		if h {
			inB++
		}
	}
	return min(inA, inB)
}

// find compares every pair of the same kind and keeps those where most sampled frames match.
func find(ctx context.Context, m Method, prints map[Item][]Frame) ([]Pair, error) {
	items := make([]Item, 0, len(prints))
	for it := range prints {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Kind+items[i].ID < items[j].Kind+items[j].ID })
	out := []Pair{}
	for i, a := range items {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		for _, b := range items[i+1:] {
			if a.Kind != b.Kind {
				continue
			}
			n, frames := m.matches(prints[a], prints[b]), min(len(prints[a]), len(prints[b]))
			if n*4 >= frames*3 {
				out = append(out, Pair{A: a, B: b, Matches: n, Frames: frames})
			}
		}
	}
	return out, nil
}
