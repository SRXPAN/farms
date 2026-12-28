package editorial

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"farms/internal/monetize"
)

// Own marks a text its author has brought ready. It walks the route of a genre, but it is never offered to a
// writer: no model invents, reads or changes it.
const Own = "own"

var ownGenre = Genre{ID: Own, Title: "Власний текст", Note: "Слова автора без змін", Pace: 1, Roles: []Role{{OwnRole, "Сцена", "the words of the author"}}}

// OwnRole is the only step of an author's text.
const OwnRole = "own"

const (
	ownShortest = 24.0  // seconds by estimate: a real voice may be a little faster and must stay over the platform minimum
	ownLongest  = 108.0 // the same distance from the upper bound
	ownTurn     = 59.0  // no platform preset covers a minute: below it the short one is kept, above it the long one
)

// WordsPerSecond is how fast a voice of the language reads at the tempo of the brand.
func WordsPerSecond(language string, ratePct int) float64 {
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	speed := perSecond[lang]
	if speed == 0 {
		speed = 2.5
	}
	return speed * (1 + float64(ratePct)/100)
}

// OwnWords are the limits of a text the voice can read in one video.
func OwnWords(language string, ratePct int) [2]int {
	speed := WordsPerSecond(language, ratePct)
	return [2]int{int(ownShortest*speed + 0.999), int(ownLongest * speed)}
}

// MeasureOwn takes the length of the text as it is and finds the platform preset around it.
func MeasureOwn(language string, ratePct, words, scenes int) (Length, string, error) {
	limits := OwnWords(language, ratePct)
	if words < limits[0] {
		return Length{}, "", fmt.Errorf("текст закороткий: слів %d, потрібно щонайменше %d", words, limits[0])
	}
	if words > limits[1] {
		return Length{}, "", fmt.Errorf("текст задовгий: слів %d, поміститься до %d", words, limits[1])
	}
	sec, id := float64(words)/WordsPerSecond(language, ratePct), monetize.Short40
	if sec > ownTurn {
		id = monetize.Rewards70
	}
	return Length{ContentLed: true, Sec: int(sec + 0.5), Words: limits, Accept: limits, Scenes: [2]int{1, max(scenes, maxOwnScenes)}}, id, nil
}

const maxOwnScenes = 30

// sentence ends at a full stop, a question or an exclamation that is followed by a new beginning.
var sentenceEnd = regexp.MustCompile(`[.!?…]+["»”’)]*\s+`)

// Sentences splits a text the way it is read aloud. A new line is a pause too.
func Sentences(text string) (out []string) {
	add := func(s string) {
		if s = strings.Join(strings.Fields(s), " "); strings.IndexFunc(s, isWord) < 0 {
			return // a lone dash or a number of stars is not speech
		}
		out = append(out, s)
	}
	for line := range strings.Lines(text) {
		from := 0
		for _, at := range sentenceEnd.FindAllStringIndex(line, -1) {
			if next := []rune(line[at[1]:]); len(next) == 0 || unicode.IsLower(next[0]) { // «напр. так»
				continue
			}
			add(line[from:at[1]])
			from = at[1]
		}
		add(line[from:])
	}
	return out
}

var errNoOwnText = errors.New("напишіть, що має сказати голос")

// CheckOwn refuses a text that is empty or has nothing to say.
func CheckOwn(text string) error {
	if len(Sentences(text)) == 0 {
		return errNoOwnText
	}
	if len([]rune(text)) > 6000 {
		return errors.New("текст задовгий для одного відео")
	}
	return nil
}
