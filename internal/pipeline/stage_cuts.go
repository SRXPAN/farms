package pipeline

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"farms/internal/artpack"
	"farms/internal/mascots"
	"farms/internal/qc"
	"farms/internal/staging"
)

// stageCut is what one planned scene became in the finished file. It goes to the passport as it is.
type stageCut struct {
	Art     []artpack.Credit `json:"art,omitempty"`
	Scene   int              `json:"scene"`
	Start   int64            `json:"start_ms"`
	End     int64            `json:"end_ms"`
	Type    string           `json:"type"`
	Emotion string           `json:"emotion,omitempty"`
	Pose    string           `json:"pose,omitempty"`
	Prop    string           `json:"prop,omitempty"`
	Side    string           `json:"side,omitempty"`
	Host    bool             `json:"host"` // the character is really on the screen
	Must    bool             `json:"host_required,omitempty"`
	Graphic string           `json:"graphic,omitempty"`
	Label   string           `json:"label,omitempty"`
	Facts   []string         `json:"facts,omitempty"`
	Reused  bool             `json:"reused,omitempty"` // taken from the render before this one
	Problem string           `json:"problem,omitempty"`
	Hides   float64          `json:"hides,omitempty"` // the share of the main thing of the shot behind the host
}

// stageAnswer is the part of the renderer's answer about the drawn scenes.
type stageAnswer struct {
	Layers   []string `json:"layers"`
	Fallback string   `json:"fallback"`
	Scene    int      `json:"scene"`
	Host     bool     `json:"host"`
	Side     string   `json:"side"`
	Pose     string   `json:"pose"`
	Reused   bool     `json:"reused"`
	Problem  string   `json:"problem"`
	Hides    float64  `json:"hides"`
}

// stageExtras adds the plan of the show to a render request. Every value is one of the short lists of the
// staging package, and the renderer checks them again.
func (e *Engine) stageExtras(extras map[string]any, who mascots.Choice, hosted bool, sb topicStoryboard) {
	mascot, _ := extras["mascot"].(map[string]any)
	if !sb.planned() || !hosted || mascot == nil {
		return
	}
	shows, sec := sb.shows()
	scenes := mascot["scenes"].([]map[string]any)
	for i, sc := range scenes {
		if i < len(sec) && sec[i] <= 0 {
			end, _ := sc["end_ms"].(int64)
			start, _ := sc["start_ms"].(int64)
			sec[i] = float64(end-start) / 1000
		}
	}
	for i, m := range staging.Moves(shows, sec) {
		if i >= len(scenes) || shows[i] == nil {
			break
		}
		scenes[i]["scene"] = i + 1
		for k, v := range stagePayload(shows[i], m) {
			scenes[i][k] = v
		}
	}
	if who.Edition != nil {
		var plan []artpack.Scene
		for i, sc := range scenes {
			pose := strVal(sc, "pose")
			if strVal(sc, "prop") != "" {
				pose = "hold"
			}
			one := artpack.Scene{Pose: pose, Emotion: strVal(sc, "emotion"), Show: strVal(sc, "show"), Prop: strVal(sc, "prop"), Side: strVal(sc, "side"), Text: strVal(sc, "text")}
			if i < len(shows) && shows[i] != nil {
				one.Want = shows[i].Layers
			}
			plan = append(plan, one)
		}
		for i, sel := range who.Edition.Pack.Choose(sb.Genre, plan) {
			scenes[i]["art"] = sel
		}
	}
	talks := func(guest string) bool {
		return slices.ContainsFunc(shows, func(s *staging.Show) bool {
			return s != nil && s.Type == staging.Dialogue && (guest == "" || s.Guest == guest)
		})
	}
	if partner, ok := mascots.Partner(e.Root, who, talks(staging.Twin)); ok && talks("") { // one guest for the whole video
		mascot["partner"] = map[string]any{"path": partner.Path, "hue": partner.Hue}
	}
}

func (s topicStoryboard) shows() ([]*staging.Show, []float64) {
	shows, sec := make([]*staging.Show, len(s.Scenes)), make([]float64, len(s.Scenes))
	for i, sc := range s.Scenes {
		shows[i], sec[i] = sc.Show, sc.Sec
	}
	return shows, sec
}

func stagePayload(show *staging.Show, m staging.Move) map[string]any {
	return map[string]any{"show": show.Type, "pose": m.Pose, "eyes": m.Eyes, "rest": m.Rest, "hold_ms": int64(m.Hold * 1000),
		"emotion": show.Emotion, "camera": m.Camera, "side": show.Side, "size_pct": show.Size, "prop": show.Prop, "must": show.NeedsHost()}
}

// staged writes down what became of every scene. The answer is not empty when a scene lost the character it
// cannot do without, or the character hides something important.
func (m *renderManifest) staged(sb topicStoryboard, data map[string]any) string {
	raw, err := json.Marshal(data["stage"])
	var answers []stageAnswer
	if err == nil {
		_ = json.Unmarshal(raw, &answers)
	}
	byScene := map[int]stageAnswer{}
	for _, a := range answers {
		byScene[a.Scene] = a
	}
	shows, _ := sb.shows()
	var lost []string
	sides := map[string]bool{}
	m.Stage = nil
	for i, show := range shows {
		if show == nil {
			continue
		}
		a := byScene[i+1]
		cut := stageCut{Scene: i + 1, Type: show.Type, Emotion: show.Emotion, Host: a.Host, Must: show.NeedsHost(), Reused: a.Reused, Problem: a.Problem, Hides: a.Hides}
		if a.Host {
			cut.Pose, cut.Prop, cut.Side = a.Pose, show.Prop, a.Side
			if show.Type == staging.Corner {
				sides[a.Side] = true
			}
		}
		if show.Type == staging.Scheme {
			cut.Graphic, cut.Label, cut.Facts = show.Graphic.Kind, show.Graphic.Label, show.Graphic.Facts
		} else if p := sb.Scenes[i].Pick; p != nil {
			cut.Label = p.Label
		}
		for _, c := range m.Cuts {
			if c.Scene == i+1 {
				if cut.End == 0 {
					cut.Start = c.Start
				}
				cut.End = c.End
			}
		}
		if cut.Problem == "" && show.HasHost() && !a.Host && (show.NeedsHost() || m.Mascot != "") {
			cut.Problem = "ведучого немає в кадрі"
		}
		if cut.Must && cut.Problem != "" {
			lost = append(lost, fmt.Sprintf("сцена %d: %s", cut.Scene, cut.Problem))
		}
		m.Stage = append(m.Stage, cut)
	}
	if m.MascotSide = ""; len(sides) == 1 {
		for side := range sides {
			m.MascotSide = side
		}
	}
	if len(lost) == 0 {
		return ""
	}
	return "ведучий обов’язковий, але " + strings.Join(lost, "; ")
}

// hostHint tells the reviewer that an optional character is missing or wears a reserve layer. It does not change the verdict.
func (m renderManifest) hostHint() (qc.Check, bool) {
	var list []string
	for _, s := range m.Stage {
		if s.Problem != "" {
			list = append(list, fmt.Sprintf("сцена %d: %s", s.Scene, s.Problem))
		}
		for _, a := range s.Art {
			if a.Fallback != "" {
				list = append(list, fmt.Sprintf("сцена %d: %s", s.Scene, a.Fallback))
			}
		}
	}
	if len(list) == 0 && m.HostProblem != "" {
		list = []string{m.HostProblem}
	}
	return qc.Check{Name: "host", Detail: strings.Join(list, "; ")}, len(list) > 0
}
