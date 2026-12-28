// Package editorial holds the pure rules of a script before any footage: genres, length, the choice
// of an idea and the checks of an editor. It knows nothing about storage, models or rendering.
package editorial

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Auto lets the writer offer genres that fit the evidence.
const Auto = "auto"

// Role is one step of a story. Several neighbouring scenes may share it.
type Role struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	brief string // what the scene does, for the writer
}

// Genre is the whole difference between two kinds of stories. One prompt reads it as data.
type Genre struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Note  string `json:"note"`
	Roles []Role `json:"roles"`

	NeedsEvidence bool `json:"needs_evidence"` // cannot be written without checked sources
	Invents       bool `json:"-"`              // may tell an openly invented story
	Pace          float64
	facts, tempo  string
	picture       string
	ending, limit string
}

// answer closes the genres whose own last step does not have to answer the hook.
var answer = Role{"answer", "Відповідь", "answer the question of the hook in one plain sentence"}

const openFacts = "Every statement about the real world needs a linked fact."

var genres = []Genre{
	{ID: "news", Title: "Новини", Note: "Подія, джерело, контекст, наслідки й чого ще не знаємо", NeedsEvidence: true, Pace: 1,
		Roles: []Role{{"event", "Подія", "what happened, asked or told through what it means for the viewer"},
			{"source", "Джерело й дата", "who reported it and on which date"}, {"context", "Контекст", "the one thing needed to understand it"},
			{"effects", "Наслідки", "what changes in practice"}, {"unknown", "Чого ще не знаємо", "what the sources do not say; name the gap, never fill it"}, answer},
		facts: "Only dated facts of the evidence. A claim of one side is told as its claim.", tempo: "calm and dense, one thought per scene",
		picture: "the place, object or document of the event; never a picture that pretends to be the event itself",
		ending:  "repeat the one practical detail the viewer needs", limit: "no invention, no guesses about motives, costs or guilt"},
	{ID: "facts", Title: "Цікаві факти", Note: "Загадка, факт і коротке пояснення", Pace: 1.05,
		Roles: []Role{{"riddle", "Загадка", "a precise question or a strange detail"}, {"fact", "Факт", "one verifiable detail per scene, each more surprising"},
			{"why", "Пояснення", "why it is so; this answers the riddle"}},
		facts: openFacts, tempo: "quick, short lines", picture: "the object of the fact in close view", ending: "the explanation closes the riddle",
		limit: "no superlatives without a source"},
	{ID: "story", Title: "Історія", Note: "Зав’язка, конфлікт, кульмінація, розв’язка", Pace: 0.95, Invents: true,
		Roles: []Role{{"setup", "Зав’язка", "who wants what and where"}, {"conflict", "Конфлікт", "what stands in the way; it grows"},
			{"climax", "Кульмінація", "the decision or the turn"}, {"resolution", "Розв’язка", "how it ended and what the hook promised"}},
		facts: "Real people, dates and events only from facts. Without facts the story is openly invented.", tempo: "starts slow, speeds up to the climax",
		picture: "one hero or place that returns", ending: "the outcome, not a moral", limit: "thoughts and dialogue of real people are never invented"},
	{ID: "fun", Title: "Розважальний", Note: "Ситуація, наростання абсурду, жарт", Pace: 1.05, Invents: true,
		Roles: []Role{{"situation", "Ситуація", "an ordinary situation with one odd detail"}, {"escalation", "Абсурд росте", "the same detail goes one step further each scene"},
			{"joke", "Жарт", "an unexpected but logical end of that same detail"}},
		facts: "Real facts keep their links. Everything else is openly a joke.", tempo: "short lines, a pause before the joke",
		picture: "the visible action that makes it funny", ending: "the joke itself, never its explanation", limit: "no jokes about real victims, no invented quotes of real people"},
	{ID: "top", Title: "Топ", Note: "Критерій, позиції за зростанням, найсильніша наприкінці", Pace: 1,
		Roles: []Role{{"criterion", "Критерій", "what is being ranked and by which criterion"}, {"item", "Позиція", "one item per scene from weaker to stronger, with the reason"},
			{"best", "Перше місце", "the strongest item and why it wins by that criterion"}},
		facts: openFacts + " The order follows the named criterion.", tempo: "even beats, the last item gets more room",
		picture: "the item itself, a different one in every scene", ending: "the winner answers the hook", limit: "do not call a personal choice a measured result"},
	{ID: "investigation", Title: "Розслідування", Note: "Питання, докази, сумніви й обмежений висновок", NeedsEvidence: true, Pace: 0.95,
		Roles: []Role{{"question", "Питання", "one question that can be checked"}, {"evidence", "Доказ", "what a source shows and who says it"},
			{"doubt", "Сумнів", "what speaks against it or is missing"}, {"conclusion", "Висновок", "only what the evidence allows, with its limit"}},
		facts: "Every scene except the question rests on a fact. Say whose claim it is.", tempo: "measured", picture: "the document, place or object of the evidence",
		ending: "a limited conclusion", limit: "no accusations, no hints at guilt"},
	{ID: "whatif", Title: "Що було б, якби", Note: "Позначене припущення, наслідки, несподіваний результат", Pace: 1, Invents: true,
		Roles: []Role{{"assumption", "Припущення", "name the assumption openly: if, imagine, suppose"}, {"effect", "Наслідок", "one consequence follows from the previous one"},
			{"surprise", "Несподіваний результат", "the least obvious consequence; it answers the hook"}},
		facts: "Known laws and facts are facts, consequences are hypotheses.", tempo: "each scene raises the scale", picture: "the changed world, clearly imagined",
		ending: "the unexpected result", limit: "a hypothesis is never told as a fact"},
	{ID: "games", Title: "Ігри", Note: "Механіка, демонстрація, пояснення", Pace: 1.05,
		Roles: []Role{{"mechanic", "Механіка", "what the player feels or sees"}, {"demo", "Демонстрація", "one concrete moment that shows it"},
			{"why", "Пояснення", "which rule or trick of the game causes it"}},
		facts: openFacts + " Features of unreleased games only from the evidence.", tempo: "energetic, follows the action", picture: "the game moment that shows the line",
		ending: "the rule in one sentence", limit: "no promised features, no rumours as facts"},
	{ID: "myths", Title: "Міфи", Note: "Твердження, перевірка, вердикт", Pace: 1,
		Roles: []Role{{"claim", "Твердження", "the common belief, named as a belief"}, {"test", "Перевірка", "what checks it, step by step"},
			{"verdict", "Вердикт", "true, false or partly, and why"}},
		facts: "The belief is marked as a belief. The test rests on facts.", tempo: "a clear pause before the verdict", picture: "the belief first, then the test",
		ending: "one-word verdict and its reason", limit: "do not invent who believes it"},
	{ID: "science", Title: "Науково-популярний", Note: "Явище, аналогія, механізм і межі аналогії", Pace: 0.95,
		Roles: []Role{{"phenomenon", "Явище", "something the viewer has seen"}, {"analogy", "Аналогія", "one everyday comparison, called a comparison"},
			{"mechanism", "Механізм", "what really happens, in order"}, {"limits", "Межі аналогії", "where the comparison stops being true"}, answer},
		facts: "The mechanism rests on facts. The analogy is a metaphor, not a fact.", tempo: "slow enough to follow", picture: "a simple view of the phenomenon or a scheme",
		ending: "the mechanism in one sentence", limit: "no false precision"},
	{ID: "minidoc", Title: "Міні-документальний", Note: "Подія, причини, розвиток, наслідки", NeedsEvidence: true, Pace: 0.9,
		Roles: []Role{{"event", "Подія", "the event, its place and period"}, {"causes", "Причини", "only causes named by a source"},
			{"course", "Розвиток", "what followed, in order of time"}, {"effects", "Наслідки", "what it changed; it answers the hook"}},
		facts: "Every scene rests on a dated fact.", tempo: "unhurried", picture: "places, archives, maps; a reconstruction is called one", ending: "the lasting consequence",
		limit: "no invented scenes, names or motives"},
}

// Genres lists every genre in the order of the form.
func Genres() []Genre { return slices.Clone(genres) }

// Find returns a genre by its ID.
func Find(id string) (Genre, bool) {
	if id == Own {
		return ownGenre, true
	}
	i := slices.IndexFunc(genres, func(g Genre) bool { return g.ID == id })
	if i < 0 {
		return Genre{}, false
	}
	return genres[i], true
}

// Valid accepts a genre a writer can take or the automatic choice.
func Valid(id string) bool {
	_, ok := Find(id)
	return ok && id != Own || id == Auto
}

var (
	errNeedsSources = errors.New("потребує перевірених джерел: увімкніть «Дослідження теми» і додайте першоджерело")
	errNotInvented  = errors.New("не може спиратися на вигадку: змініть тип матеріалу або виберіть «Історія», «Розважальний» чи «Що було б, якби»")
)

// Fits explains why a genre cannot use the evidence of a topic. An empty kind means no research.
func (g Genre) Fits(kind string) error {
	switch {
	case kind == "fiction" && !g.Invents:
		return fmt.Errorf("жанр «%s» %w", g.Title, errNotInvented)
	case g.NeedsEvidence && kind == "":
		return fmt.Errorf("жанр «%s» %w", g.Title, errNeedsSources)
	}
	return nil
}

// Allowed lists the genres the writer may offer, the most natural first.
func Allowed(wanted, kind, tone string) ([]Genre, error) {
	if wanted != Auto {
		g, ok := Find(wanted)
		if !ok {
			return nil, errors.New("невідомий жанр")
		}
		return []Genre{g}, g.Fits(kind)
	}
	order := map[string][]string{
		"news": {"news", "investigation"}, "fiction": {"story", "fun", "whatif"}, "hypothesis": {"whatif", "science"},
		"explain": {"facts", "science", "games", "myths", "top", "minidoc", "investigation"},
	}[kind]
	if order == nil {
		order = []string{"facts", "games", "top", "science", "myths", "whatif", "fun"}
	}
	first := map[string]string{"top_list": "top", "storytelling": "minidoc"}[tone]
	if i := slices.Index(order, first); i > 0 {
		order = append([]string{first}, slices.Delete(slices.Clone(order), i, i+1)...)
	}
	out := make([]Genre, len(order))
	for i, id := range order {
		out[i], _ = Find(id)
	}
	return out, nil
}

// Brief is the genre as the writer reads it.
func (g Genre) Brief() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Genre %q. Steps in this exact order, every step at least once, neighbouring scenes may share a step:\n", g.ID)
	for i, r := range g.Roles {
		fmt.Fprintf(&b, "%d. role %q: %s.\n", i+1, r.ID, r.brief)
	}
	fmt.Fprintf(&b, "Facts: %s\nTempo: %s.\nPicture: %s.\nEnding: %s.\nLimits: %s.", g.facts, g.tempo, g.picture, g.ending, g.limit)
	return b.String()
}

// Menu is one line of a genre for the choice of an idea.
func (g Genre) Menu() string {
	steps := make([]string, len(g.Roles))
	for i, r := range g.Roles {
		steps[i] = r.ID
	}
	return fmt.Sprintf("- %q: %s. Limits: %s", g.ID, strings.Join(steps, " -> "), g.limit)
}

// RoleTitle names a step for the author.
func (g Genre) RoleTitle(id string) string {
	for _, r := range g.Roles {
		if r.ID == id {
			return r.Title
		}
	}
	return ""
}
