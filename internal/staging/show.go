// Package staging holds the pure rules of how a scene is shown: footage, the drawn host, a scheme made of
// checked data or a talk of two characters. It draws nothing and knows nothing about files. A model may only
// choose from the lists below, so nothing it writes becomes a path, a command or a picture code.
package staging

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// Compositions of a scene.
const (
	Shot     = "shot"     // footage on the whole screen
	Corner   = "corner"   // footage with the host in a corner
	Host     = "host"     // the host on the whole screen
	Scheme   = "scheme"   // a drawn explanation, with the host next to it when there is one
	Reaction = "reaction" // the host close up
	Dialogue = "dialogue" // two characters answer each other
)

var Types = []string{Shot, Corner, Host, Scheme, Reaction, Dialogue}

// Styles of a whole video.
const (
	Auto   = "auto"
	Shots  = "shots"
	Hosted = "host"
	Mixed  = "mixed"
)

var Styles = []string{Auto, Shots, Hosted, Mixed}

// Things the host can hold.
const (
	Card = "card"
	Lens = "lens"
)

var Props = []string{"", Card, Lens}

// Limits of what an author may set.
const (
	MinSize, MaxSize = 20, 45
	MaxTurns         = 6
)

// Show is the plan of one scene. It is stored with the scene and read by the renderer after one more check.
type Show struct {
	Type    string   `json:"type"`
	Emotion string   `json:"emotion"`
	Pose    string   `json:"pose,omitempty"` // empty follows the emotion
	Side    string   `json:"side,omitempty"` // empty follows the brand
	Size    int      `json:"size_pct,omitempty"`
	Prop    string   `json:"prop,omitempty"`
	Must    bool     `json:"must,omitempty"` // the scene makes no sense without its host
	Graphic *Graphic `json:"graphic,omitempty"`
	Turns   []Turn   `json:"turns,omitempty"`
	Guest   string   `json:"guest,omitempty"`  // Twin when both characters of a talk are of one kind
	Layers  []string `json:"layers,omitempty"` // drawings an author has picked from the library of the host
	By      string   `json:"by,omitempty"`     // «author» is never replaced by a rule
}

// Turn is one line of a dialogue. Who ties the voice, the order and the mouth to one character: «a» is the
// host of the brand, «b» the guest.
type Turn struct {
	Who  string `json:"who"`
	Text string `json:"text"`
}

// Twin is a guest that looks like the host in another colour: two robots, two cats.
const Twin = "twin"

// ByAuthor marks a scene a person has set.
const ByAuthor = "author"

// NeedsShot reports whether the scene is made of footage. A scene without a plan is.
func (s *Show) NeedsShot() bool { return s == nil || s.Type == Shot || s.Type == Corner }

// NeedsHost reports whether the scene is lost without its character.
func (s *Show) NeedsHost() bool {
	return s != nil && (s.Must || s.Type == Host || s.Type == Reaction || s.Type == Dialogue)
}

// HasHost reports whether a character is wanted at all.
func (s *Show) HasHost() bool { return s != nil && s.Type != Shot }

// Footage returns the plan of a scene that has got a shot by the choice of its author.
func (s *Show) Footage(host bool) *Show {
	next := *s
	next.Type, next.Turns, next.Guest, next.Prop, next.Pose, next.Must, next.Layers, next.By = Shot, nil, "", "", "", false, nil, ByAuthor
	if host {
		next.Type = Corner
	}
	return &next
}

var layer = regexp.MustCompile(`^[a-z][a-zA-Z0-9_-]{0,60}\.png$`)

// Check refuses everything outside the lists. It is the only gate for the answers of a model and for edits.
func (s Show) Check() error {
	switch {
	case !slices.Contains(Types, s.Type):
		return errors.New("невідомий вигляд сцени")
	case !slices.Contains(Emotions, s.Emotion):
		return errors.New("невідома емоція")
	case s.Pose != "" && !slices.Contains(Poses, s.Pose):
		return errors.New("невідома поза")
	case s.Side != "" && s.Side != "left" && s.Side != "right":
		return errors.New("ведучий стоїть ліворуч або праворуч")
	case s.Size != 0 && (s.Size < MinSize || s.Size > MaxSize):
		return errors.New("розмір ведучого має бути 20–45%")
	case s.Guest != "" && s.Guest != Twin:
		return errors.New("невідомий співрозмовник")
	case !slices.Contains(Props, s.Prop):
		return errors.New("невідомий предмет")
	case len(s.Layers) > 4 || slices.ContainsFunc(s.Layers, func(n string) bool { return !layer.MatchString(n) }):
		return errors.New("невідомий шар ведучого")
	case s.Type == Scheme && s.Graphic == nil:
		return errors.New("для схеми потрібні дані")
	case s.Type == Dialogue:
		return checkTurns(s.Turns)
	}
	if s.Graphic != nil {
		return s.Graphic.shape()
	}
	return nil
}

func checkTurns(turns []Turn) error {
	if len(turns) < 2 || len(turns) > MaxTurns {
		return errors.New("у діалозі має бути від 2 до 6 реплік")
	}
	both := map[string]bool{}
	for _, t := range turns {
		if t.Who != "a" && t.Who != "b" || strings.TrimSpace(t.Text) == "" {
			return errors.New("кожна репліка діалогу має мовця й текст")
		}
		both[t.Who] = true
	}
	if len(both) < 2 {
		return errors.New("у діалозі мають говорити обидва персонажі")
	}
	return nil
}

// Speaks reports whether the turns say exactly the words of the scene, in the same order.
func Speaks(turns []Turn, narration string) bool {
	var all []string
	for _, t := range turns {
		all = append(all, strings.Fields(t.Text)...)
	}
	return slices.Equal(all, strings.Fields(narration))
}

// both reports a talk where each of the two characters says something.
func both(turns []Turn) bool {
	a := slices.ContainsFunc(turns, func(t Turn) bool { return t.Who == "a" })
	b := slices.ContainsFunc(turns, func(t Turn) bool { return t.Who == "b" })
	return a && b && !slices.ContainsFunc(turns, func(t Turn) bool { return t.Who != "a" && t.Who != "b" })
}

// Style decides how a video of this genre is shown. The order comes first, then the brand, then the genre.
func Style(order, brand, genre string) string {
	for _, s := range []string{order, brand} {
		if s == Shots || s == Hosted || s == Mixed {
			return s
		}
	}
	switch genre {
	case "whatif", "myths": // nobody has filmed the idea itself
		return Hosted
	case "minidoc", "games": // the record is the point
		return Shots
	}
	return Mixed
}
