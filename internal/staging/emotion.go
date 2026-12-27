package staging

import (
	"regexp"
	"slices"
)

// Emotions of the host. The writer picks one, the core gives it a face, a gesture and a camera.
const (
	Neutral   = "neutral"
	Curious   = "curious"
	Shock     = "shock"
	Humor     = "humor"
	Thinking  = "thinking"
	Serious   = "serious"
	Anger     = "anger"
	Suspicion = "suspicion"
	Delight   = "delight"
	Sadness   = "sadness"
)

var Emotions = []string{Neutral, Curious, Shock, Humor, Thinking, Serious, Anger, Suspicion, Delight, Sadness}

// Poses are the layers of a character. A pack without one of them falls back to a simpler pose.
var Poses = []string{"idle", "wave", "point", "cheer", "think", "shrug", "hold"}

// Act is an emotion in terms of the renderer.
type Act struct {
	Pose, Eyes, Rest, Camera string
}

var acts = map[string]Act{
	Neutral:   {"idle", "open", "smile", ""},
	Curious:   {"think", "up", "smile", "zoom_in"},
	Shock:     {"cheer", "wide", "flat", "zoom_in"},
	Humor:     {"shrug", "happy", "smile", ""},
	Thinking:  {"think", "up", "flat", "zoom_out"},
	Serious:   {"point", "open", "flat", ""},
	Anger:     {"point", "angry", "sad", "zoom_in"},
	Suspicion: {"think", "squint", "flat", "zoom_in"},
	Delight:   {"cheer", "happy", "smile", ""},
	Sadness:   {"idle", "sad", "sad", "zoom_out"},
}

// ActOf returns the look of an emotion, the neutral one for an unknown name.
func ActOf(emotion string) Act {
	if a, ok := acts[emotion]; ok {
		return a
	}
	return acts[Neutral]
}

// The English «war» needs a word before it: in German it only means «was».
var grave = regexp.MustCompile(`(?i)загин|загибл|смерт|помер|убит|вбив|війн|терор|жертв|поранен|катастроф|рак(?:у|ом)?(?:[^\p{L}]|$)|самогуб|насильс|голод(?:у|ом)|\b(?:killed|died|death|dead|terror\w*|victims?|suicide|cancer|murder\w*|genocide|injured|abuse|(?:a|the|at|of|world|civil) war|krieg(?:e|es|s)?|getötet\w*|gestorben|ermordet\w*|todesopfer|selbstmord)\b`)

// Sober reports a story that must not be joked about.
func Sober(genre, text string) bool {
	return slices.Contains([]string{"news", "investigation", "minidoc"}, genre) || grave.MatchString(text)
}

// Feel cleans the emotion a model offered. mood is the free word of an older script.
func Feel(offered, mood string, sober bool) string {
	e := offered
	if !slices.Contains(Emotions, e) {
		e = fromMood(mood)
	}
	if sober {
		switch e {
		case Humor, Delight:
			return Neutral
		case Shock:
			return Serious
		}
	}
	return e
}

var moods = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`(?i)shock|surpris|wow|stun|epic|wild|extrem`), Shock},
	{regexp.MustCompile(`(?i)curio|myster|intrig|wonder`), Curious},
	{regexp.MustCompile(`(?i)fun|humor|humour|play|joke|absurd|silly`), Humor},
	{regexp.MustCompile(`(?i)think|reflect|thought|calm|ponder`), Thinking},
	{regexp.MustCompile(`(?i)serious|tense|grave|dark|dramat`), Serious},
	{regexp.MustCompile(`(?i)angr|rage|furious|outrag`), Anger},
	{regexp.MustCompile(`(?i)suspic|doubt|skept|scept|uneas`), Suspicion},
	{regexp.MustCompile(`(?i)delight|joy|happy|excit|energ|hype|inspir|triumph|warm`), Delight},
	{regexp.MustCompile(`(?i)sad|melanch|grief|sorrow|lonely`), Sadness},
}

func fromMood(mood string) string {
	for _, m := range moods {
		if m.re.MatchString(mood) {
			return m.to
		}
	}
	return Neutral
}

const (
	restSec    = 4.0 // arms that never rest take the eyes away from the words
	gestureSec = 2.5
)

// Move is what the host does in one scene.
type Move struct {
	Pose, Eyes, Rest, Camera string
	Hold                     float64 // seconds the gesture lasts, then the arms go down
}

// Moves gives every scene its gesture. The same gesture is not repeated in the next scene and a new one waits
// until the arms have rested. A pose or a thing chosen by the author always stays.
func Moves(shows []*Show, sec []float64) []Move {
	out := make([]Move, len(shows))
	at, free, before := 0.0, 0.0, ""
	for i, s := range shows {
		if s != nil && s.HasHost() {
			a := ActOf(s.Emotion)
			m := Move{Pose: a.Pose, Eyes: a.Eyes, Rest: a.Rest, Camera: a.Camera}
			switch {
			case s.Prop != "":
				m.Pose = "hold"
			case s.Pose != "":
				m.Pose = s.Pose
			case s.Type == Scheme:
				m.Pose = "point"
			case m.Pose != "idle" && (at < free || m.Pose == before):
				m.Pose = "idle"
			}
			if m.Hold = sec[i]; m.Pose != "idle" {
				if s.Prop == "" {
					m.Hold = min(sec[i], max(gestureSec, sec[i]*0.6))
				}
				free = at + m.Hold + restSec
			}
			before, out[i] = m.Pose, m
		}
		at += sec[i]
	}
	return out
}
