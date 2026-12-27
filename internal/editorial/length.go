package editorial

import (
	"fmt"
	"strings"

	"farms/internal/monetize"
)

// ByContent is the length that follows the material instead of a fixed preset.
const ByContent = "by_content"

// perSecond is how many words a voice says in a second at its normal tempo.
var perSecond = map[string]float64{"en": 2.75, "uk": 2.3, "pl": 2.3, "de": 2.35, "es": 2.8, "fr": 2.8}

const (
	openingSec  = 9.0 // the hook and the answer
	perFactSec  = 9.0 // a fact with what it means
	plainFacts  = 3   // without research the writer gets the usual short video
	longestSec  = 100.0
	longerFacts = 4 // facts a video over a minute needs
)

// Length is the word budget of one script. It stays inside the platform preset that stores the video,
// so the voice, the quality check and the channels keep their own limits.
type Length struct {
	ContentLed bool   `json:"by_content,omitempty"`
	Sec        int    `json:"sec"`
	Words      [2]int `json:"words"`
	Accept     [2]int `json:"accept_words"`
	Scenes     [2]int `json:"scenes"`
}

// Preset applies the budget to the platform preset.
func (l Length) Preset(id string) monetize.Preset {
	p := monetize.PresetFor(id)
	if l.Sec == 0 {
		return p
	}
	p.TargetSec, p.MinWords, p.MaxWords = l.Sec, l.Words[0], l.Words[1]
	p.AcceptMinWords, p.AcceptMaxWords = l.Accept[0], l.Accept[1]
	p.MinScenes, p.MaxScenes = l.Scenes[0], l.Scenes[1]
	p.AcceptMinScenes, p.AcceptMaxScenes = l.Scenes[0], l.Scenes[1]
	p.MinShots = l.Scenes[0]
	return p
}

// Measure chooses the length of a script. A fixed preset keeps its numbers and is refused when the
// evidence is too thin for it. facts < 0 means that the topic has no research.
func Measure(preset, language string, ratePct, facts int, g Genre) (Length, string, error) {
	if preset != ByContent {
		p := monetize.PresetFor(preset)
		if p.ID == monetize.Rewards70 && facts >= 0 && facts < longerFacts {
			return Length{}, "", fmt.Errorf("для ролика на 70 с замало фактів: %d з %d. Виберіть «40 с» чи «За змістом» або додайте джерело", facts, longerFacts)
		}
		return Length{Sec: p.TargetSec, Words: [2]int{p.MinWords, p.MaxWords}, Accept: [2]int{p.AcceptMinWords, p.AcceptMaxWords},
			Scenes: [2]int{max(p.AcceptMinScenes, len(g.Roles)), p.AcceptMaxScenes}}, p.ID, nil
	}
	if facts < 0 {
		facts = plainFacts
	}
	sec := min(longestSec, (openingSec+perFactSec*float64(facts))/max(0.5, g.Pace))
	id := monetize.Short40
	short, long := monetize.PresetFor(monetize.Short40), monetize.PresetFor(monetize.Rewards70)
	switch {
	case sec > long.MinVoiceSec+5:
		id = monetize.Rewards70
	case sec > short.MaxVoiceSec-4: // between the two presets no platform accepts the video
		sec = short.MaxVoiceSec - 4
	default:
		sec = max(sec, short.MinVoiceSec+4)
	}
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	speed := perSecond[lang]
	if speed == 0 {
		speed = 2.5
	}
	speed *= 1 + float64(ratePct)/100
	at := func(sec float64) int { return int(sec*speed + 0.5) }
	limit := monetize.PresetFor(id)
	scenes := max(len(g.Roles), int(sec/7))
	accept := [2]int{at(max(limit.MinVoiceSec+1, sec*0.75)), at(min(limit.MaxVoiceSec-1, sec*1.25))}
	return Length{ContentLed: true, Sec: int(sec + 0.5), Words: [2]int{max(accept[0], at(sec*0.9)), min(accept[1], at(sec*1.1))}, Accept: accept,
		Scenes: [2]int{len(g.Roles), min(limit.AcceptMaxScenes, max(scenes+2, int(sec/3.5)))}}, id, nil
}
