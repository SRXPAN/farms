// Package drama turns the role of a scene into delivery and montage: how fast and with which pause it is
// spoken, how long its shots stay, where a transition is heard and how loud the music is. The numbers are
// starting points for the ear of the author. The package knows nothing about engines or files.
package drama

// Steps of a story every genre is told with.
const (
	Hook     = "hook"
	Context  = "context"
	Proof    = "proof"
	Explain  = "explain"
	Turn     = "turn"
	Climax   = "climax"
	Answer   = "answer"
	Ending   = "ending"
	Dialogue = "dialogue"
)

// Beat is how one scene is delivered and cut.
type Beat struct {
	ID      string  `json:"id"`
	RatePct int     `json:"rate_pct"` // added to the tempo of the brand
	PauseMs int     `json:"pause_ms"` // silence after the scene
	Hold    float64 `json:"hold"`     // length of a shot against the pace of the brand
	Accent  bool    `json:"accent"`   // the only place for a transition and its sound
	Music   float64 `json:"music"`    // level against the setting of the brand
}

var beats = map[string]Beat{
	Hook:     {RatePct: 5, PauseMs: 150, Hold: 0.8, Music: 1},
	Context:  {PauseMs: 200, Hold: 1.1, Music: 0.8},
	Proof:    {PauseMs: 200, Hold: 1, Music: 0.8},
	Explain:  {PauseMs: 200, Hold: 1.15, Music: 0.7},
	Turn:     {RatePct: -5, PauseMs: 350, Hold: 1.2, Accent: true, Music: 0.9},
	Climax:   {RatePct: 8, PauseMs: 250, Hold: 0.8, Accent: true, Music: 1.2},
	Answer:   {RatePct: -2, PauseMs: 350, Hold: 1.2, Music: 0.85},
	Ending:   {RatePct: -2, PauseMs: 400, Hold: 1.3, Music: 0.7},
	Dialogue: {PauseMs: 200, Hold: 1.2, Music: 0.7},
}

// roles maps the steps of the genres to the common ones. A role that is not here explains.
var roles = map[string]string{
	"news/event": Hook, "news/source": Proof, "news/context": Context, "news/effects": Proof, "news/unknown": Turn,
	"facts/riddle": Hook, "facts/fact": Proof, "facts/why": Explain,
	"story/setup": Context, "story/conflict": Proof, "story/climax": Climax, "story/resolution": Answer,
	"fun/situation": Context, "fun/escalation": Proof, "fun/joke": Turn,
	"top/criterion": Context, "top/item": Proof, "top/best": Climax,
	"investigation/question": Hook, "investigation/evidence": Proof, "investigation/doubt": Turn, "investigation/conclusion": Answer,
	"whatif/assumption": Context, "whatif/effect": Proof, "whatif/surprise": Turn,
	"games/mechanic": Context, "games/demo": Climax, "games/why": Explain,
	"myths/claim": Context, "myths/test": Proof, "myths/verdict": Turn,
	"science/phenomenon": Context, "science/analogy": Proof, "science/mechanism": Explain, "science/limits": Turn,
	"minidoc/event": Context, "minidoc/causes": Proof, "minidoc/course": Proof, "minidoc/effects": Answer,
}

// Plan delivers a story. A story without a genre is spoken and cut as before, so its plan is empty. A sober
// theme is never hurried and gets no transition sound.
func Plan(genre string, scenes []string, sober bool) []Beat {
	if genre == "" || len(scenes) == 0 {
		return nil
	}
	out := make([]Beat, len(scenes))
	for i, role := range scenes {
		id := roles[genre+"/"+role]
		switch {
		case i == 0:
			id = Hook
		case i == len(scenes)-1:
			id = Ending
		case role == "answer":
			id = Answer
		case id == "":
			id = Explain
		}
		if i > 0 && id == Hook {
			id = Context
		}
		b := beats[id]
		b.ID = id
		if i > 0 && out[i-1].ID == id { // several scenes of one step make one accent
			b.Accent = false
		}
		if sober {
			b.RatePct, b.Accent, b.Music = min(0, b.RatePct), false, min(0.8, b.Music)
		}
		out[i] = b
	}
	return out
}
