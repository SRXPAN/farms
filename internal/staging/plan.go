package staging

import (
	"slices"

	"farms/internal/direction"
)

// Line is what the plan reads about one scene.
type Line struct {
	Text, Mood string
	Need       direction.Need
	Offer      *Show // what the writer or the author wants
}

// Order is what the plan reads about the whole video.
type Order struct {
	Style string // shots, host or mixed
	Host  bool   // the brand has a character that can be drawn
	Talk  bool   // there is a second voice, so two characters can answer each other
	Sober bool
}

// Plan decides how every scene is shown before any footage is looked for. The choice of an author stays.
func Plan(lines []Line, o Order, ev Evidence) []*Show {
	out := make([]*Show, len(lines))
	for i, l := range lines {
		s := &Show{}
		if l.Offer != nil {
			*s = *l.Offer
		}
		if out[i] = s; s.By == ByAuthor {
			continue
		}
		s.Emotion, s.By, s.Must = Feel(s.Emotion, l.Mood, o.Sober), "", false
		s.Pose, s.Side, s.Size, s.Layers = "", "", 0, nil
		if !slices.Contains(Props, s.Prop) {
			s.Prop = ""
		}
		if s.Guest != Twin {
			s.Guest = ""
		}
		if s.Graphic != nil {
			s.Graphic, _ = s.Graphic.Prove(l.Text, l.Need.Kind, ev)
		}
		s.settle(i == 0 || i == len(lines)-1, l, o, ev)
		if s.Type != Dialogue {
			s.Guest = ""
		}
	}
	Vary(out, lines, o, ev)
	return out
}

// Vary breaks a row of scenes where the same host stands the same way: every second one gets the thought of the scene
// on a card, or the face close up. A viewer of nine still scenes in a row leaves. It changes nothing the second time.
func Vary(shows []*Show, lines []Line, o Order, ev Evidence) {
	card := false
	for i := 1; i < len(shows); i++ {
		s := shows[i]
		if s == nil || shows[i-1] == nil || s.Type != Host || shows[i-1].Type != Host || s.By == ByAuthor {
			continue
		}
		next := *s
		if g := Thought(lines[i].Text, lines[i].Need.Kind, ev); g != nil && !card && i < len(shows)-1 {
			next.Type, next.Graphic, next.Prop, next.Must, card = Scheme, g, "", o.Style == Hosted && o.Host, true
		} else {
			next.Type, card = Reaction, false
		}
		shows[i] = &next
	}
}

func (s *Show) settle(edge bool, l Line, o Order, ev Evidence) {
	switch {
	case o.Style == Shots:
		s.Type, s.Graphic, s.Turns, s.Prop = Shot, nil, nil, ""
	case o.Style == Hosted || l.Need.Kind == direction.Scheme || l.Need.Kind == direction.Host:
		s.explain(s.Type, edge, l, o, ev)
	default:
		// A record of the event stays whole, any other footage leaves a corner to the host. A checked scheme
		// stays with the scene as its reserve.
		s.Turns, s.Prop, s.Type = nil, "", Corner
		if !o.Host || l.Need.Kind == direction.Event || l.Need.Kind == direction.Archive {
			s.Type = Shot
		}
	}
}

// explain picks the drawn composition. Without a character only a scheme can be drawn, and a scene that has
// nothing to draw goes back to the footage. A talk needs a second voice, so a rule never starts one: the
// words of an offered dialogue are told by the host alone unless there is a voice for both.
func (s *Show) explain(wants string, edge bool, l Line, o Order, ev Evidence) {
	if s.Graphic == nil && !edge {
		s.Graphic = Derive(l.Text, l.Need.Kind, ev)
	}
	switch {
	case wants == Dialogue && o.Host && o.Talk && len(s.Turns) > 1 && len(s.Turns) <= MaxTurns && Speaks(s.Turns, l.Text) && both(s.Turns):
		s.Type, s.Graphic, s.Prop = Dialogue, nil, ""
		return
	case wants == Reaction && o.Host:
		s.Type, s.Graphic = Reaction, nil
	case s.Graphic != nil:
		s.Type, s.Prop, s.Must = Scheme, "", o.Style == Hosted && o.Host
	case o.Host:
		s.Type = Host
	default:
		s.Type = Shot
	}
	s.Turns = nil
}

// Cover finds another honest way to tell a scene that got no footage. It reports false when there is none.
func Cover(s *Show, l Line, o Order, ev Evidence) (*Show, bool) {
	if s == nil || s.By == ByAuthor || o.Style == Shots {
		return s, false
	}
	next := *s
	next.explain("", false, l, o, ev)
	return &next, !next.NeedsShot()
}
