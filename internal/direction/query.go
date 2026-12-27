package direction

import (
	"slices"
	"strings"
)

// Search words added to a topic without its own ones. Trailers and gameplay belong to games only.
var (
	plainWords  = []string{"footage", "b-roll 4k", "documentary"}
	gameWords   = []string{"official trailer", "gameplay no commentary", "cinematic 4k"}
	plainRefill = []string{"archive footage", "aerial view", "close up 4k", "stock video", "on location", "raw video", "history", "explained visuals", "timelapse"}
	gameRefill  = []string{"gameplay no commentary", "cinematic trailer", "showcase", "walkthrough no commentary", "4k footage", "teaser",
		"graphics comparison", "b-roll", "open world tour"}
	gameNames = words("game games gaming gameplay videogame gta minecraft roblox fortnite cyberpunk valorant dota csgo steam playstation xbox nintendo gamepad esports rpg гра ігри гри ігор грі гру ігровий ігрова геймплей геймери консоль")
)

// IsGame decides by the genre. Without one it looks for plain words of the topic, never at the brand: a
// brand about games may well tell about the Titanic.
func IsGame(genre string, about ...string) bool {
	if genre != "" && genre != "auto" {
		return genre == "games"
	}
	return slices.ContainsFunc(split(strings.Join(about, " ")), func(w string) bool { return gameNames[w] })
}

// Modifiers returns the default search words, wider ones after the first round.
func Modifiers(game bool, round int) []string {
	first, more := plainWords, plainRefill
	if game {
		first, more = gameWords, gameRefill
	}
	if round <= 0 {
		return slices.Clone(first)
	}
	return slices.Clone(more)
}

// Wanted is one scene that still needs footage.
type Wanted struct {
	Need   Need
	Visual string
}

const maxQueries = 6

// Queries turns the missing scenes into short searches, one per scene and round. Libraries join all words
// with «and», so two or three precise words find more than a sentence. topic is used only for the pictures
// of the event itself: a proper name in its own language is how archives describe it.
func Queries(topic string, missing []Wanted, round int) []string {
	var out []string
	add := func(q string) bool {
		list := strings.Fields(q)
		q = strings.Join(list[:min(5, len(list))], " ")
		if len([]rune(q)) < 3 || len(out) >= maxQueries || slices.ContainsFunc(out, func(have string) bool { return strings.EqualFold(have, q) }) {
			return false
		}
		out = append(out, q)
		return true
	}
	for _, w := range missing {
		n := w.Need
		if n.Kind == Scheme && !n.Similar || n.Kind == Host && !n.Similar {
			continue // no library has it
		}
		var object, second string
		if len(n.Objects) > 0 {
			object = n.Objects[round%len(n.Objects)]
			second = n.Objects[(round+1)%len(n.Objects)]
		}
		var tries []string
		if n.Kind == Event || n.Kind == Archive {
			place := n.Place
			if place == "" {
				place = topic
			}
			tries = append(tries, strings.TrimSpace(place+" "+object), strings.TrimSpace(topic+" "+n.Time))
		}
		if n.Similar {
			tries = append(tries, strings.TrimSpace(object+" "+n.Action), object, subject(w.Visual), head(object), second)
		}
		for i := range tries {
			if add(tries[(i+round)%len(tries)]) {
				break
			}
		}
	}
	return out
}

func head(phrase string) string {
	list := split(phrase)
	if len(list) == 0 {
		return ""
	}
	return list[len(list)-1]
}
