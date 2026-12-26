package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"farms/internal/sanity"
)

// maxCliches is how many worn-out phrases a script may keep. One is natural speech, more is filler.
const maxCliches = 1

// scriptDoctor sends a script back once when it leans on filler. It costs nothing when the script is
// good, and never blocks a video: the second version passes whatever it says.
type scriptDoctor struct {
	phrases []string
	used    bool
}

func newScriptDoctor(root, lang string) *scriptDoctor {
	raw, _ := os.ReadFile(filepath.Join(root, "config", "sanity", "cliches_"+sanity.NormalizeLang(lang)+".txt"))
	d := &scriptDoctor{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			d.phrases = append(d.phrases, spaced(line))
		}
	}
	return d
}

// spaced lowers a text to words between single spaces, so a phrase matches whole words only.
func spaced(text string) string {
	words := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(text, "’", "'")), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
	return " " + strings.Join(words, " ") + " "
}

func (d *scriptDoctor) check(s topicStoryboard) error {
	if d.used {
		return nil
	}
	text := spaced(strings.Join(append(s.narration(), s.HookText), " . "))
	var found []string
	for _, p := range d.phrases {
		if strings.Contains(text, p) && !slices.Contains(found, strings.TrimSpace(p)) {
			found = append(found, strings.TrimSpace(p))
		}
	}
	if len(found) <= maxCliches {
		return nil
	}
	d.used = true
	return fmt.Errorf("шаблонні слова без змісту: %s. Заміни їх конкретикою: що саме видно, хто, де, скільки", strings.Join(found, ", "))
}

// formats alternate from video to video. YouTube does not monetize series built from one template.
var formats = []string{
	"Quick facts: three concrete observations, each more surprising than the last.",
	"Myth versus reality: state a common belief, then show what the footage and context actually say.",
	"Question and answer: ask one precise question in the hook, give clues scene by scene, answer it at the end.",
	"Countdown: three items from good to best, announce each number aloud.",
	"Comparison: put two things side by side and give the viewer a clear verdict.",
}

// formatInstruction picks the format of the next video. A brand that chose its own story shape keeps it.
func formatInstruction(tone string, made int) string {
	if tone == "storytelling" || tone == "top_list" {
		return ""
	}
	return "\nFormat of this video: " + formats[made%len(formats)]
}
