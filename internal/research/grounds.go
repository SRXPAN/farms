package research

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// These helpers let an editor compare a finished line with the evidence by the rules that built it.

// Unproven returns the numbers of a line that none of the given texts contains. A unit counts only when
// both sides name one, so «з 9:00» still rests on «from 9 am».
func Unproven(line string, texts []string) []string {
	var known []string
	for _, t := range texts {
		known = append(known, sign(t, time.Time{}, false).numbers...)
	}
	var out []string
	for _, n := range sign(line, time.Time{}, false).numbers {
		if !slices.ContainsFunc(known, func(k string) bool { return sameNumber(n, k) }) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

var numberParts = regexp.MustCompile(`^([0-9][0-9.,:/-]*|--\d{2}-\d{2})(.*)$`)

func sameNumber(a, b string) bool {
	x, y := numberParts.FindStringSubmatch(a), numberParts.FindStringSubmatch(b)
	if x == nil || y == nil {
		return a == b
	}
	if x[2] != "" && y[2] != "" && x[2] != y[2] {
		return false
	}
	hour := func(v string) string { return strings.TrimPrefix(strings.TrimSuffix(v, ":00"), "0") }
	// A date may be told without its year, and a year without its date.
	date := func(full, part string) bool {
		return len(full) == 10 && (strings.TrimPrefix(part, "--") == full[5:] || part == full[:4])
	}
	return x[1] == y[1] || (strings.HasSuffix(x[1], ":00") || strings.HasSuffix(y[1], ":00")) && hour(x[1]) == hour(y[1]) ||
		date(x[1], y[1]) || date(y[1], x[1])
}

var (
	causal = regexp.MustCompile(`(?i)\b(?:because(?: of)?|due to|caused(?: by)?|causes|leads? to|led to|as a result(?: of)?|that['’]s why|thanks to)\b|(?:^|[^\p{L}])(?:бо|тому що|оскільки|внаслідок|унаслідок|спричин\p{L}*|призв\p{L}* до|завдяки|через те|через)(?:[^\p{L}]|$)|\b(?:weil|wegen|ponieważ|dlatego|z powodu|porque|debido a|parce que|à cause)\b`)
	// «Через міст» is a way and «через годину» is a time, not a cause.
	passage = regexp.MustCompile(`(?i)(?:(?:переїха|переїд|проїха|проїд|їха|їде|пройти|перейти)\p{L}*\s+(?:\p{L}+\s+)?|(?:переїзд|проїзд|їзд|перехід|дорог|шлях)\p{L}*\s+)через|через\s+(?:міст|мост|річк|парк|вулиц|ліс|пол[ея]|місто|\d|кільк|пів|годин|хвилин|рік|рок|тижд|день|дні|дня|місяц|секунд|мить)`)
)

// Cause returns the part of a line that names a cause, "" when it names none.
func Cause(line string) string {
	line = passage.ReplaceAllString(line, " ")
	at := causal.FindStringIndex(line)
	if at == nil {
		return ""
	}
	if tail := strings.TrimSpace(line[at[1]:]); tail != "" {
		return tail
	}
	return line
}

// Overlap counts the meaningful words of a that b also has, in any form, and all such words of a.
func Overlap(a, b string) (shared, size int) {
	x, y := sign(a, time.Time{}, false), sign(b, time.Time{}, false)
	left, right := slices.Concat(x.words, x.numbers), slices.Concat(y.words, y.numbers)
	return within(left, right, false), len(left)
}
