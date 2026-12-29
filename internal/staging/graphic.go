package staging

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"farms/internal/direction"
	"farms/internal/research"
)

// Kinds of a drawn explanation. All of them share one frame, one type scale and one set of marks.
const (
	Fact     = "fact"     // a checked statement on a card
	Number   = "number"   // one large value with its unit
	Compare  = "compare"  // two values side by side
	Bars     = "bars"     // two to six values from one zero line
	Timeline = "timeline" // two to five moments in order
	Title    = "title"    // the thought of the scene in a few words
	Quote    = "quote"    // words of a source, or the line of the host itself
	Object   = "object"   // a silhouette with a callout
	Route    = "route"    // stops on a way, on a map only with proven coordinates
)

var Kinds = []string{Fact, Number, Compare, Bars, Timeline, Title, Quote, Object, Route}

// Shapes are the silhouettes the renderer can draw from plain geometry.
var Shapes = []string{"bus", "car", "house", "person", "phone", "book", "clock", "coin", "tree", "bridge", "document", "bulb", "lever", "drop"}

// Tints are the colours of the marks. The words always stay in the ink of the frame.
var Tints = []string{"blue", "teal", "green", "amber", "red", "violet"}

// Graphic is the data of one explanation. Only the core fills Num, the coordinates and Label.
type Graphic struct {
	Kind  string   `json:"kind"`
	Title string   `json:"title,omitempty"`
	Text  string   `json:"text,omitempty"` // the statement, the quote or the callout
	Value string   `json:"value,omitempty"`
	Unit  string   `json:"unit,omitempty"`
	From  string   `json:"from,omitempty"` // who said the quote
	Shape string   `json:"shape,omitempty"`
	Tint  string   `json:"tint,omitempty"`
	Items []Item   `json:"items,omitempty"`
	Facts []string `json:"facts,omitempty"`
	Label string   `json:"label,omitempty"` // what the viewer is told about the picture
}

// Item is one bar, moment or stop.
type Item struct {
	Label string  `json:"label"`
	Value string  `json:"value,omitempty"`
	Mark  bool    `json:"mark,omitempty"` // an arrow points at it
	Num   float64 `json:"num,omitempty"`
	Lat   float64 `json:"lat,omitempty"`
	Lon   float64 `json:"lon,omitempty"`
}

// Placed reports a route whose every stop has proven coordinates.
func (g *Graphic) Placed() bool {
	return g.Kind == Route && !slices.ContainsFunc(g.Items, func(i Item) bool { return i.Lat == 0 && i.Lon == 0 })
}

// Evidence is what the numbers, names and quotes of a graphic may come from.
type Evidence struct {
	Known   []string          // the topic, the brief and the checked facts
	Facts   map[string]string // ID -> text of the usable facts
	Quotes  []string          // exact fragments of the sources
	Fiction bool              // an openly invented story has its own numbers
}

var (
	code   = regexp.MustCompile(`[<>{}\\\x00-\x1f]|://|\.\./|\$\(`)
	digits = regexp.MustCompile(`\d`)
	points = regexp.MustCompile(`(-?\d{1,2}\.\d{2,})[°\s]*[,;]\s*(-?\d{1,3}\.\d{2,})`)
)

func (g Graphic) texts() []string {
	out := []string{g.Title, g.Text, strings.TrimSpace(g.Value + " " + g.Unit), g.From}
	for _, i := range g.Items {
		out = append(out, i.Label, i.Value)
	}
	return out
}

// shape checks everything that needs no evidence.
func (g Graphic) shape() error {
	if !slices.Contains(Kinds, g.Kind) {
		return errors.New("невідома графіка")
	}
	if g.Tint != "" && !slices.Contains(Tints, g.Tint) {
		return errors.New("невідомий колір графіки")
	}
	for _, t := range g.texts() {
		if code.MatchString(t) {
			return errors.New("у графіці дозволено лише звичайний текст")
		}
	}
	for _, l := range []struct {
		text string
		max  int
		name string
	}{{g.Title, 60, "заголовок"}, {g.Text, 140, "текст"}, {g.Value, 18, "число"}, {g.Unit, 24, "одиниця"}, {g.From, 48, "автор слів"}} {
		if utf8.RuneCountInString(l.text) > l.max {
			return fmt.Errorf("%s графіки задовгий: до %d символів", l.name, l.max)
		}
	}
	low, high := 0, 0
	switch g.Kind {
	case Number:
		if !digits.MatchString(g.Value) {
			return errors.New("вкажіть число")
		}
	case Fact, Title, Quote:
		if strings.TrimSpace(g.Text) == "" {
			return errors.New("вкажіть текст графіки")
		}
	case Object:
		if !slices.Contains(Shapes, g.Shape) {
			return errors.New("оберіть готовий силует")
		}
		if utf8.RuneCountInString(g.Text) > 60 { // the callout has half a card
			return errors.New("підпис предмета задовгий: до 60 символів")
		}
	case Compare:
		low, high = 2, 2
	case Bars:
		low, high = 2, 6
	case Timeline, Route:
		low, high = 2, 5
	}
	if len(g.Items) < low || len(g.Items) > high {
		return fmt.Errorf("для цієї графіки потрібно від %d до %d позицій", low, high)
	}
	for _, i := range g.Items {
		if strings.TrimSpace(i.Label) == "" || utf8.RuneCountInString(i.Label) > 28 || utf8.RuneCountInString(i.Value) > 18 {
			return errors.New("кожна позиція має підпис до 28 символів і значення до 18")
		}
	}
	return nil
}

// Prove checks a graphic against the evidence and fills what only the core may fill. Nothing is corrected in
// silence: a value without a source refuses the whole graphic.
func (g Graphic) Prove(line, need string, ev Evidence) (*Graphic, error) {
	if err := g.shape(); err != nil {
		return nil, err
	}
	known := slices.Clone(ev.Known)
	if ev.Fiction {
		known = append(known, line)
	}
	for _, t := range g.texts() {
		if missing := research.Unproven(t, known); len(missing) > 0 {
			return nil, fmt.Errorf("у доказах немає: %s", strings.Join(missing, ", "))
		}
	}
	g.Facts = slices.DeleteFunc(slices.Clone(g.Facts), func(id string) bool { return ev.Facts[id] == "" })
	g.Items = slices.Clone(g.Items)
	said := []string{line}
	for _, text := range ev.Facts {
		said = append(said, text)
	}
	slices.Sort(said[1:])
	for k := range g.Items {
		i := &g.Items[k]
		i.Num, i.Lat, i.Lon = 0, 0, 0
		if !named(i.Label, i.Value, said) {
			return nil, fmt.Errorf("докази не пов’язують «%s» зі значенням «%s»", i.Label, i.Value)
		}
		if g.Kind == Route {
			i.Lat, i.Lon = coordinates(i.Label, ev.Facts)
		}
	}
	if err := g.values(); err != nil {
		return nil, err
	}
	if g.Kind == Quote {
		source := []string{line}
		if g.From != "" {
			source = ev.Quotes
		}
		if !slices.ContainsFunc(source, func(s string) bool { return strings.Contains(plain(s), plain(g.Text)) }) {
			return nil, errors.New("таких слів немає в джерелі")
		}
	}
	g.Label = ""
	switch {
	case need == direction.Reconstruction:
		g.Label = direction.Reconstruction
	case g.Kind == Object, g.Kind == Route && !g.Placed(), ev.Fiction && g.Kind != Title && g.Kind != Quote:
		g.Label = direction.Scheme
	}
	return &g, nil
}

// named reports whether one statement holds both the name and the value of an item.
func named(label, value string, said []string) bool {
	return slices.ContainsFunc(said, func(s string) bool {
		shared, size := research.Overlap(label, s)
		return (shared > 0 || size == 0) && len(research.Unproven(value, []string{s})) == 0
	})
}

func (g *Graphic) values() error {
	switch g.Kind {
	case Compare, Bars:
		for k := range g.Items {
			n, err := strconv.ParseFloat(strings.NewReplacer(" ", "", "\u00a0", "", ",", ".", "%", "").Replace(g.Items[k].Value), 64)
			if err != nil || n < 0 {
				return errors.New("для порівняння потрібні додатні числа")
			}
			g.Items[k].Num = n
		}
		if !slices.ContainsFunc(g.Items, func(i Item) bool { return i.Num > 0 }) {
			return errors.New("усі значення дорівнюють нулю")
		}
	case Timeline:
		if !slices.IsSortedFunc(g.Items, func(a, b Item) int { return strings.Compare(moment(a.Value), moment(b.Value)) }) {
			return errors.New("моменти часу стоять не за порядком")
		}
	}
	return nil
}

// moment compares only what is surely comparable: clock times and years. The rest keeps its order.
func moment(v string) string {
	if h, m, ok := strings.Cut(v, ":"); ok && len(m) == 2 {
		return fmt.Sprintf("%02s:%s", h, m)
	}
	if len(v) == 4 && strings.Trim(v, "0123456789") == "" {
		return v
	}
	return ""
}

// coordinates are taken only from a fact that names the place itself.
func coordinates(label string, facts map[string]string) (lat, lon float64) {
	for _, text := range facts {
		if shared, size := research.Overlap(label, text); size == 0 || shared < size {
			continue
		}
		if m := points.FindAllStringSubmatch(text, -1); len(m) == 1 {
			lat, _ = strconv.ParseFloat(m[0][1], 64)
			lon, _ = strconv.ParseFloat(m[0][2], 64)
			if lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 {
				return lat, lon
			}
		}
	}
	return 0, 0
}

func plain(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}
