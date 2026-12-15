package pipeline

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"farms/internal/db"
)

// UTF-8 bytes conservatively bound byte-fallback tokenizers regardless of language.
// Leave a separate slice for performance feedback and compare against ALL history locally.
const memoryBytes = 2400

func clipText(v string, n int) string {
	if len(v) <= n {
		return v
	}
	for n > 0 && !utf8.RuneStart(v[n]) {
		n--
	}
	return v[:n]
}

func storyMemory(angles []db.TopicAngle, feedback string) string {
	var b strings.Builder
	if feedback != "" {
		b.WriteString(clipText(feedback, 600) + "\n")
	}
	if len(angles) == 0 {
		b.WriteString("none")
	}
	for i := len(angles) - 1; i >= 0; i-- {
		a := angles[i]
		line := "- " + clipText(a.AngleTitle, 200) + ": " + clipText(a.HookSummary, 260) + "\n"
		if b.Len()+len(line) > memoryBytes {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}

func terms(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// Token sets catch reordered wording, bigrams catch small edits in a longer thesis.
// Deliberately skip tiny generic hook summaries, e.g. "why".
func similarAngle(a, b string, minWords int) bool {
	x, y := terms(a), terms(b)
	if min(len(x), len(y)) < minWords {
		return false
	}
	if strings.Join(x, " ") == strings.Join(y, " ") {
		return true
	}
	if min(len(x), len(y)) < 3 {
		return false
	}
	score := func(n int) float64 {
		seen := map[string]uint8{}
		for i, t := range [][]string{x, y} {
			for j := 0; j <= len(t)-n; j++ {
				seen[strings.Join(t[j:j+n], " ")] |= 1 << i
			}
		}
		both := 0
		for _, mask := range seen {
			if mask == 3 {
				both++
			}
		}
		return float64(both) / float64(len(seen))
	}
	return score(1) >= 0.72 || score(2) >= 0.58
}
