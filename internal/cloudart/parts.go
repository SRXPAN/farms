package cloudart

import (
	"regexp"
	"slices"
	"strings"
)

// Part is one drawing of the set. Its name is the name of the layer in a pack.
type Part struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Group string `json:"group"`
	Kind  string `json:"kind"`
	Must  bool   `json:"must"`
	Basic bool   `json:"basic"` // offered from the start
	ask   string
}

const (
	TrialPart = "trial"
	outfit    = "outfit_"
)

var parts = []Part{
	{"eyes_closed", "Закриті очі", "Обличчя", "eyes", true, true, "both eyes are closed, as in a blink"},
	{"mouth_D", "Відкритий рот", "Мова", "mouth", true, true, "the mouth is wide open, as when saying a long A"},
	{"eyes_happy", "Радість", "Обличчя", "eyes", false, true, "the eyes are happy smiling arcs, the mouth stays the same"},
	{"eyes_wide", "Подив", "Обличчя", "eyes", false, true, "the eyes are wide open in surprise, the mouth stays the same"},
	{"eyes_sad", "Смуток", "Обличчя", "eyes", false, false, "the eyes and brows are sad, the mouth stays the same"},
	{"eyes_angry", "Гнів", "Обличчя", "eyes", false, false, "the eyes and brows are angry, the mouth stays the same"},
	{"eyes_squint", "Роздум", "Обличчя", "eyes", false, false, "the eyes are narrowed in doubt with one raised brow, the mouth stays the same"},
	{"mouth_C", "Рот напіввідкритий", "Мова", "mouth", false, true, "the mouth is half open, as when saying E"},
	{"mouth_E", "Рот округлий", "Мова", "mouth", false, true, "the mouth is a round open O"},
	{"body_wave", "Вітання", "Жести", "body", false, true, "the character raises one hand beside the head and waves, the hand does not cover the face"},
	{"body_point", "Показує", "Жести", "body", false, true, "the character points to the side with one hand at the height of the chest"},
	{"body_cheer", "Радіє", "Жести", "body", false, false, "the character raises both arms to the sides in joy, the hands do not cover the face"},
	{"body_think", "Думає", "Жести", "body", false, false, "the character holds one hand under the chin without touching the face"},
	{"body_shrug", "Не знає", "Жести", "body", false, false, "the character shrugs with both palms open to the sides"},
}

func Parts() []Part { return slices.Clone(parts) }

// PartOf finds a drawing of the set. The clothes are described by the owner.
func (o Order) PartOf(name string) (Part, bool) {
	if i := slices.IndexFunc(parts, func(p Part) bool { return p.Name == name }); i >= 0 {
		return parts[i], true
	}
	if n, ok := strings.CutPrefix(name, outfit); ok && len(n) == 1 && n[0] >= '1' && int(n[0]-'0') <= len(o.Outfits) {
		what := o.Outfits[n[0]-'1']
		return Part{Name: name, Label: what, Group: "Одяг", Kind: "outfit",
			ask: "the character wears " + what + " on the body, the head stays without it, the shape of the body does not change"}, true
	}
	return Part{}, false
}

var green = regexp.MustCompile(`(?i)green|зелен|лайм|салат|м.ятн|смараг|lime|mint|emerald`)

// backdrop is a plain colour the character does not have, so it can be cut away.
func (o Order) backdrop() string {
	if green.MatchString(o.Look) {
		return "solid flat bright magenta (#e614c8) background"
	}
	return "solid flat bright green (#18d63c) background"
}

// Ask builds the words of a request. Only the description of the owner is added to fixed phrases.
func (o Order) Ask(p Part) string {
	if p.Name == TrialPart {
		from := "Full body cartoon mascot character: " + o.Look + "."
		if len(o.Refs) > 0 {
			from = "The character of the reference picture as a full body cartoon mascot: " + o.Look + "."
		}
		return from + " Front view, standing straight in a calm pose, both arms relaxed and a little away from the body, open eyes looking at the viewer," +
			" small closed smiling mouth, the head clearly separated from the body by a neck line. One character only, centred, whole figure visible with empty" +
			" space on every side. Clean dark outline, flat colours, no shadow on the ground, no text. " + o.backdrop() + "."
	}
	return "The same character in the same style, colours, size and position. Change only this: " + p.ask +
		". Everything else stays exactly as in the picture, with the same " + o.backdrop() + ", no text."
}

// Outfit checks one description of clothes. It becomes a public label of the pack.
func Outfit(v string) (string, bool) {
	v = strings.Join(strings.Fields(v), " ")
	return v, regexp.MustCompile(`^[\pL\pN ,'’-]{3,30}$`).MatchString(v) && len(v) <= 60
}
