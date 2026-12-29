package pipeline

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"farms/internal/research"
	"farms/internal/staging"
)

// work is what the comparison reads about one video.
type work struct {
	id string
	sb topicStoryboard
	m  renderManifest
}

func (w work) start(scene int) int64 {
	for _, c := range w.m.Cuts {
		if max(1, c.Scene) == scene {
			return c.Start
		}
	}
	return 0
}

func (w work) title() string { return cmp.Or(w.sb.AngleTitle, w.sb.HookText, w.id) }

// step is one element of a sequence and the scene it stands in.
type step struct {
	scene int
	is    string
}

// plan is how the scenes follow each other. The finished montage is asked first, then the script.
func (w work) plan() (out []step) {
	for i, sc := range w.sb.Scenes {
		show := staging.Shot
		if sc.Show != nil {
			show = sc.Show.Type
			if sc.Show.Graphic != nil && show == staging.Scheme {
				show += ":" + sc.Show.Graphic.Kind
			}
		}
		if at := slices.IndexFunc(w.m.Stage, func(s stageCut) bool { return s.Scene == i+1 }); at >= 0 {
			show = w.m.Stage[at].Type
			if g := w.m.Stage[at].Graphic; g != "" {
				show += ":" + g
			}
		}
		out = append(out, step{i + 1, show})
	}
	return out
}

func (w work) moves() (out []step) {
	for _, s := range w.m.Stage {
		if s.Host {
			out = append(out, step{s.Scene, s.Emotion + "/" + s.Pose + "/" + s.Prop})
		}
	}
	return out
}

func (w work) graphics() (out []step) {
	for _, s := range w.plan() {
		if kind, ok := strings.CutPrefix(s.is, staging.Scheme+":"); ok {
			out = append(out, step{s.scene, kind})
		}
	}
	return out
}

func (w work) shots() (out []step) {
	for _, c := range w.m.Cuts {
		if c.Shot != "" && !slices.ContainsFunc(out, func(s step) bool { return s.is == c.Shot }) {
			out = append(out, step{max(1, c.Scene), c.Shot})
		}
	}
	return out
}

func kindsOf(list []step) int {
	seen := map[string]bool{}
	for _, s := range list {
		seen[s.is] = true
	}
	return len(seen)
}

// sameOrder accepts one other step in a long sequence, and none in a short one.
func sameOrder(a, b []step, least int) bool {
	short, long := min(len(a), len(b)), max(len(a), len(b))
	if short < least {
		return false
	}
	head := 0
	for head < short && a[head].is == b[head].is {
		head++
	}
	tail := 0
	for tail < short-head && a[len(a)-1-tail].is == b[len(b)-1-tail].is {
		tail++
	}
	missed := long - head - tail
	return missed == 0 || missed == 1 && short >= 7
}

// says returns the scene with the same thought.
func (w work) says(text string, least int) int {
	return 1 + slices.IndexFunc(w.sb.Scenes, func(sc storyScene) bool { return alike(sc.said(), text, least) })
}

func (w work) sceneWith(shot string) int {
	for _, s := range w.shots() {
		if s.is == shot {
			return s.scene
		}
	}
	return 0
}

// fresh names a middle scene of this video the brand has not told yet. It is empty when there is none.
func (w work) fresh(past []work, fromEnd bool) string {
	var free []int
	for i := 1; i < len(w.sb.Scenes)-1; i++ {
		text := w.sb.Scenes[i].said()
		if len(terms(text)) >= 4 && !slices.ContainsFunc(past, func(p work) bool { return p.says(text, 4) > 0 }) {
			free = append(free, i)
		}
	}
	if len(free) == 0 {
		return ""
	}
	i := free[0]
	if fromEnd {
		i = free[len(free)-1]
	}
	return fmt.Sprintf("сцени %d: «%s»", i+1, w.sb.Scenes[i].said())
}

// unused builds the advice around a scene nobody has told yet, or says it without one.
func unused(scene, with, without string) string {
	if scene == "" {
		return without
	}
	return with + scene
}

// spare offers a checked reserve of the scene that no earlier video has shown.
func (w work) spare(s step, past []work) string {
	if s.scene <= len(w.sb.Scenes) {
		if p := w.sb.Scenes[s.scene-1].Pick; p != nil {
			for _, id := range p.Spare {
				if w.sceneWith(id) == 0 && !slices.ContainsFunc(past, func(old work) bool { return old.sceneWith(id) > 0 }) {
					return fmt.Sprintf("Постав у сцену %d запасний кадр, якого бренд ще не показував", s.scene)
				}
			}
		}
	}
	return fmt.Sprintf("Знайди для сцени %d інший кадр", s.scene)
}

// middleOfRun is the place where a change is seen best: inside the longest stretch of one kind.
func middleOfRun(list []step) step {
	best, from, length := 0, 0, 0
	for i := range list {
		if i > 0 && list[i].is != list[i-1].is {
			from = i
		}
		if n := i - from + 1; n > length {
			best, length = from, n
		}
	}
	return list[best+length/2]
}

func otherShow(kind string) string {
	switch kind {
	case staging.Host:
		return "ведучий крупно"
	case staging.Corner:
		return "лише кадр без ведучого"
	case staging.Shot:
		return "кадр із ведучим у кутку"
	}
	return "лише ведучий"
}

// otherFeeling picks a calm emotion the host does not have in this video, so it suits a sober theme as well.
func otherFeeling(moves []step) string {
	for _, e := range [][2]string{{staging.Curious, "цікавість"}, {staging.Serious, "серйозність"}, {staging.Thinking, "роздум"}} {
		if !slices.ContainsFunc(moves, func(s step) bool { return strings.HasPrefix(s.is, e[0]+"/") }) {
			return e[1]
		}
	}
	return "спокій"
}

// alike compares two lines the way the angles are compared, and also in other forms of the same words. A short line
// counts only when it is repeated to the letter.
func alike(a, b string, least int) bool {
	x, y := terms(a), terms(b)
	if len(x) >= 2 && slices.Equal(x, y) || similarAngle(a, b, least) {
		return true
	}
	if !related(x, y) {
		return false
	}
	shared, size := research.Overlap(a, b)
	back, all := research.Overlap(b, a)
	return min(size, all) >= least && shared*10 >= size*8 && back*10 >= all*8
}

// related is the cheap question before the exact one: do half of the words begin like a word of the other line.
func related(x, y []string) bool {
	begin := func(w string) string {
		r := []rune(w)
		return string(r[:min(len(r), 3)])
	}
	n := 0
	for _, w := range x {
		if slices.ContainsFunc(y, func(o string) bool { return begin(o) == begin(w) }) {
			n++
		}
	}
	return n > 0 && n*2 >= len(x)
}
