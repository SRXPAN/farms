package pipeline

import (
	"regexp"
	"slices"
)

var sourceSaid = regexp.MustCompile(`\b(pexels|pixabay|commons): (HTTP (\d{3})|\w+)`)

// sourceWords explains what a library answered: a quota passes by itself, a key has to be replaced.
func sourceWords(text string) string {
	return sourceSaid.ReplaceAllStringFunc(text, func(found string) string {
		m := sourceSaid.FindStringSubmatch(found)
		name := map[string]string{"pexels": "Pexels", "pixabay": "Pixabay", "commons": "Wikimedia Commons"}[m[1]]
		switch m[3] {
		case "429":
			return name + ": ліміт запитів вичерпано, він оновиться сам. Кадри взято з інших джерел"
		case "400", "401", "403":
			return name + ": ключ не прийнято, перевірте його в «Налаштування → Підключення»"
		}
		return name + ": сервіс не відповів"
	})
}

func sourceWarnings(raw []string) []string {
	out := []string{}
	for _, text := range raw {
		if words := sourceWords(text); !slices.Contains(out, words) {
			out = append(out, words)
		}
	}
	return out
}
