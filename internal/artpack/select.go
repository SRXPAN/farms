package artpack

import (
	"slices"
	"strings"
)

// Scene is what the plan of the show asks from a pack.
type Scene struct {
	Pose, Emotion, Prop, Show, Text, Side string
	Want                                  []string // layers an author has picked for this scene
}

// Selection is the choice for one scene. It is made once, before the render, and goes to the passport.
type Selection struct {
	Pose       string `json:"pose,omitempty"`
	Expression string `json:"expression,omitempty"`
	Outfit     string `json:"outfit,omitempty"`
	Prop       string `json:"prop,omitempty"`
	Fallback   string `json:"fallback,omitempty"`
}

// Choose matches the layers with a whole plan. One outfit is worn from the first scene to the last and must
// fit every gesture. A gesture is not repeated in the next scene while the pack has another one for it. The
// choice of an author goes first, and a layer that does not fit is named instead of being drawn wrongly.
func (p Pack) Choose(genre string, scenes []Scene) []Selection {
	outfit, why := p.dress(genre, scenes)
	result := make([]Selection, len(scenes))
	before := ""
	for i, s := range scenes {
		if s.Show == "shot" {
			before = ""
			continue
		}
		c := Selection{Outfit: outfit}
		notes := []string{why}
		why = "" // said once
		for _, slot := range []struct {
			role string
			to   *string
			fits func(File) bool
		}{
			{"pose", &c.Pose, func(f File) bool { return slices.Contains(f.Poses, s.Pose) }},
			{"expression", &c.Expression, func(f File) bool { return f.Tags[0] == s.Emotion && f.fits(s.Pose) }},
			{"prop", &c.Prop, func(f File) bool { return f.Tags[0] == s.Prop && f.fits(s.Pose) }},
		} {
			best := 0
			for _, f := range p.Files {
				if f.Role != slot.role {
					continue
				}
				wanted := slices.Contains(s.Want, f.Name)
				if !slot.fits(f) {
					if wanted {
						notes = append(notes, "обраний шар "+f.Name+" не підходить до цієї сцени")
					}
					continue
				}
				score := 2 + 2*f.about(genre, s)
				if wanted {
					score += 1000
				} else if f.Name == before {
					score = 1
				}
				if score > best {
					best, *slot.to = score, f.Name
				}
			}
		}
		_, base := p.Lookup("body_" + s.Pose + ".png")
		if base && c.Pose == before && !slices.Contains(s.Want, c.Pose) {
			c.Pose = "" // the drawing of the main set is an equal of the one just shown
		}
		if !base && c.Pose == "" {
			notes = append(notes, "немає пози "+s.Pose+", використано базову")
		}
		if _, ok := p.Lookup("prop_" + s.Prop + ".png"); !ok && s.Prop != "" && c.Prop == "" {
			notes = append(notes, "немає предмета "+s.Prop)
		}
		for _, name := range s.Want {
			if _, ok := p.Lookup(name); !ok {
				notes = append(notes, "у цій версії набору немає шару "+name)
			}
		}
		c.Fallback = strings.Join(slices.DeleteFunc(notes, func(n string) bool { return n == "" }), "; ")
		result[i], before = c, c.Pose
	}
	return result
}

func (p Pack) dress(genre string, scenes []Scene) (name, why string) {
	best, some, wanted := 0, false, ""
	for _, f := range p.Files {
		if f.Role != "outfit" {
			continue
		}
		some = true
		asked := slices.ContainsFunc(scenes, func(s Scene) bool { return slices.Contains(s.Want, f.Name) })
		if slices.ContainsFunc(scenes, func(s Scene) bool { return s.Show != "shot" && !slices.Contains(f.Poses, s.Pose) }) {
			if asked {
				wanted = "обраний одяг " + f.Name + " підходить не до всіх жестів"
			}
			continue
		}
		score := 1
		for _, s := range scenes {
			score += f.about(genre, s)
		}
		if asked {
			score += 1000
		}
		if score > best {
			best, name = score, f.Name
		}
	}
	if wanted == "" && some && name == "" {
		wanted = "немає одягу для всіх жестів, використано базовий вигляд"
	}
	return name, wanted
}

// fits reports whether a layer may be worn with a pose. A layer without poses goes with all of them.
func (f File) fits(pose string) bool { return len(f.Poses) == 0 || slices.Contains(f.Poses, pose) }

// about counts how many tags of a layer the scene names: its genre, view, side, emotion or words.
func (f File) about(genre string, s Scene) (n int) {
	text := strings.ToLower(s.Text)
	for _, t := range f.Tags {
		t = strings.ToLower(t)
		if t == genre || t == s.Show || t == s.Side || t == s.Emotion || len([]rune(t)) > 2 && strings.Contains(text, t) {
			n++
		}
	}
	return n
}

// Coverage counts the different drawings of every role over the main set. A copy in another colour has the
// same silhouette, so it is not counted as a new gesture, look or outfit.
func (p Pack) Coverage(files map[string][]byte) map[string]int {
	out, seen := map[string]int{}, map[string]bool{}
	for _, f := range p.Files {
		if f.Role == "base" {
			continue
		}
		key := f.Role + silhouette(files[f.Name])
		if f.Role == "illustration" {
			key = f.Role + f.SHA
		}
		if !seen[key] {
			seen[key] = true
			out[f.Role]++
		}
	}
	return out
}

// Extra lists the drawings an author may pick for a scene.
func (p Pack) Extra() []File {
	return slices.DeleteFunc(slices.Clone(p.Files), func(f File) bool { return f.Role == "base" || f.Role == "illustration" })
}
