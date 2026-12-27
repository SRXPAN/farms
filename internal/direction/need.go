// Package direction holds the pure rules between a finished text and its picture: what a scene has to show,
// how to look for it, whether a shot really shows it and how many seconds there are. It never says that a
// picture proves a date, a person or a place: no model can see that.
package direction

import (
	"slices"
	"strings"
	"unicode"
)

// Kinds of a picture. A viewer may be misled only by the first two, so they are never replaced in silence.
const (
	Event          = "event"          // the event itself, recorded
	Archive        = "archive"        // an older record of the same thing
	Illustration   = "illustration"   // something similar that explains the line
	Reconstruction = "reconstruction" // staged or drawn as it could have been
	Scheme         = "scheme"         // a map, a diagram, numbers
	Host           = "host"           // the narrator explains it
)

var Kinds = []string{Event, Archive, Illustration, Reconstruction, Scheme, Host}

// Need is what one scene has to show. Everything is plain English: tags and the picture model read English.
type Need struct {
	Kind    string   `json:"kind"`
	Objects []string `json:"objects,omitempty"` // must be visible, the most important first
	Action  string   `json:"action,omitempty"`
	Place   string   `json:"place,omitempty"`
	Time    string   `json:"time,omitempty"`
	Avoid   []string `json:"avoid,omitempty"` // would mislead the viewer
	// Similar allows a labelled picture of something similar when the thing itself is not found.
	Similar bool `json:"similar"`
}

// Line is the part of a scene the rules read.
type Line struct {
	Role, Stance, Visual string
	Facts                int
}

// Evidence genres tell about real events, so their pictures carry a label.
func Evidence(genre string) bool {
	return slices.Contains([]string{"news", "investigation", "minidoc"}, genre)
}

// Complete fills what the writer left out. A script without needs gets careful ones from its text.
func Complete(n *Need, line Line, genre string) Need {
	var out Need
	if n != nil {
		out = *n
	}
	if !slices.Contains(Kinds, out.Kind) {
		out.Kind, out.Similar = Illustration, true
		if Evidence(genre) && line.Facts > 0 && slices.Contains([]string{"event", "evidence", "course"}, line.Role) {
			out.Kind, out.Similar = Event, false
			if genre == "minidoc" {
				out.Kind, out.Similar = Archive, true
			}
		}
	}
	if out.Kind == Illustration {
		out.Similar = true
	}
	out.Objects, out.Avoid = short(out.Objects, 4), short(out.Avoid, 6)
	if len(out.Objects) == 0 {
		out.Objects = short([]string{subject(line.Visual)}, 1)
	}
	for _, p := range []*string{&out.Action, &out.Place, &out.Time} {
		if list := short([]string{*p}, 1); len(list) == 1 {
			*p = list[0]
		} else {
			*p = ""
		}
	}
	return out
}

func short(list []string, limit int) []string {
	var out []string
	for _, s := range list {
		s = strings.ToLower(strings.Join(strings.Fields(s), " "))
		if s != "" && len(s) <= 60 && !slices.Contains(out, s) && len(out) < limit {
			out = append(out, s)
		}
	}
	return out
}

var (
	joints  = words("with in on at of over under near by from to into behind beside during before after while and through across against inside outside that which above along around")
	fillers = words("a an the some one two three close view shot wide of up its his her their this that very is are being")
)

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

func split(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// subject is the head of a description: «an empty bridge over a river» is about an empty bridge.
func subject(visual string) string {
	var out []string
	for _, w := range split(visual) {
		if joints[w] && len(out) > 0 {
			break
		}
		if !joints[w] && !fillers[w] {
			out = append(out, w)
		}
	}
	return strings.Join(out[:min(3, len(out))], " ")
}

// Label is what a viewer has to be told about a picture that is not the event itself. year is empty when
// the age of the footage is unknown.
func Label(n Need, genre, year string) string {
	switch {
	case n.Kind == Reconstruction:
		return Reconstruction
	case year != "" && (Evidence(genre) || n.Kind == Archive):
		return Archive
	case n.Kind == Event || n.Kind == Archive || Evidence(genre):
		return Illustration
	}
	return ""
}

var labels = map[string]map[string]string{
	Illustration:   {"uk": "Ілюстрація", "en": "Illustration", "pl": "Ilustracja", "de": "Symbolbild", "es": "Ilustración", "fr": "Illustration"},
	Archive:        {"uk": "Архів", "en": "Archive", "pl": "Archiwum", "de": "Archiv", "es": "Archivo", "fr": "Archives"},
	Scheme:         {"uk": "Умовна схема", "en": "Schematic", "pl": "Schemat umowny", "de": "Schema", "es": "Esquema", "fr": "Schéma"},
	Reconstruction: {"uk": "Реконструкція", "en": "Reconstruction", "pl": "Rekonstrukcja", "de": "Nachgestellt", "es": "Reconstrucción", "fr": "Reconstitution"},
}

// LabelText is the label on the screen in the language of the video.
func LabelText(label, language, year string) string {
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	text := labels[label][lang]
	if text == "" {
		text = labels[label]["en"]
	}
	if label == Archive && year != "" && text != "" {
		text += ", " + year
	}
	return text
}

// Year reads a four-digit year from the date an archive states.
func Year(taken string) string {
	for _, w := range split(taken) {
		if len(w) >= 4 && w[:4] >= "1800" && w[:4] <= "2100" && strings.Trim(w[:4], "0123456789") == "" && (len(w) == 4 || len(w) == 8) {
			return w[:4]
		}
	}
	return ""
}
