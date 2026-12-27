package editorial

import (
	"regexp"
	"strings"

	"farms/internal/research"
)

// A person in a clip says what they think. These words turn it into a confirmed event.
var certain = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(підтверджен\p{L}*|підтвердил\p{L}*|офіційн\p{L}*|доведен\p{L}*|breaking|confirmed|confirms|official|officially|proven)(?:[^\p{L}]|$)`)

// CheckDonor compares the hook and the caption of a clip with what is said in it. Words are compared only
// inside one language. An empty speech leaves nothing to compare with.
func CheckDonor(hook, caption, speech string, sameLanguage bool) []Problem {
	var out []Problem
	for _, part := range [][2]string{{OfHook, hook}, {OfCaption, caption}} {
		if missing := research.Unproven(part[1], []string{speech}); len(missing) > 0 && speech != "" {
			out = append(out, Problem{Code: "number", Scene: part[0], Why: "У кліпі не звучить: " + strings.Join(missing, ", "), Fix: "Прибери це число", Level: Block})
		}
		if m := certain.FindStringSubmatch(part[1]); m != nil && !strings.Contains(strings.ToLower(speech), strings.ToLower(m[1])) {
			out = append(out, Problem{Code: "opinion", Scene: part[0], Why: "Слова з кліпу подано як підтверджений факт: «" + m[1] + "»", Fix: "Скажи, хто це каже або думає", Level: Block})
		}
	}
	if shared, size := research.Overlap(hook, speech); sameLanguage && speech != "" && size > 0 && shared == 0 {
		out = append(out, Problem{Code: "hook", Scene: OfHook, Why: "Хук не про те, що звучить у кліпі", Fix: "Візьми предмет або питання з мовлення кліпу", Level: Serious})
	}
	if _, size := research.Overlap(caption, ""); size < 2 {
		out = append(out, Problem{Code: "caption", Scene: OfCaption, Why: "Підпис не каже, про що кліп", Fix: "Назви предмет і що з ним відбувається", Level: Serious})
	}
	return out
}
