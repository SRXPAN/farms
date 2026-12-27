package speech

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	timeRe   = regexp.MustCompile(`^([01]?\d|2[0-4])[:.]([0-5]\d)$`)
	clockRe  = regexp.MustCompile(`^([01]?\d|2[0-4]):([0-5]\d)$`)
	dayRe    = regexp.MustCompile(`^(0?[1-9]|[12]\d|3[01])\.(0?[1-9]|1[0-2])\.((?:1\d|20)\d\d)$`)
	isoRe    = regexp.MustCompile(`^((?:1\d|20)\d\d)-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$`)
	romanRe  = regexp.MustCompile(`^(?:X{0,2})(?:IX|IV|V?I{0,3})$`)
	rangeRe  = regexp.MustCompile(`^([\d:.,]+)[-–—]([\d:.,]+)$`)
	suffixRe = regexp.MustCompile(`^(\d+)[-–]?(\p{L}+)$`)
)

// amount is a number with the sign or the unit written next to it: «$5», «15%», «120км», «3,5».
type amount struct {
	whole    int64
	fraction string // digits after the point, empty for a whole number
	unit     string // lower case
	signed   string // "-" or "+"
}

// readAmount understands digits with either separator. group is the thousands separator of the language.
func readAmount(core, group string) (amount, bool) {
	var a amount
	s := strings.ToLower(core)
	for _, sign := range []string{"−", "-", "+"} {
		if rest, ok := strings.CutPrefix(s, sign); ok {
			a.signed, s = map[string]string{"−": "-", "-": "-", "+": "+"}[sign], rest
		}
	}
	for _, m := range []string{"$", "€", "£", "₴"} {
		if rest, ok := strings.CutPrefix(s, m); ok {
			a.unit, s = m, rest
		}
	}
	end := strings.IndexFunc(s, func(r rune) bool { return (r < '0' || r > '9') && r != '.' && r != ',' })
	if end < 0 {
		end = len(s)
	}
	digits, rest := s[:end], s[end:]
	if rest != "" {
		if a.unit != "" {
			return a, false
		}
		a.unit = rest
	}
	if digits == "" || digits[0] < '0' || digits[0] > '9' || digits[len(digits)-1] == '.' || digits[len(digits)-1] == ',' {
		return a, false
	}
	digits = strings.ReplaceAll(digits, group, "")
	whole, fraction, split := strings.Cut(strings.ReplaceAll(digits, ",", "."), ".")
	if split && (fraction == "" || strings.Contains(fraction, ".")) || len(whole) > 12 || len(whole) > 1 && whole[0] == '0' {
		return a, false
	}
	n, err := strconv.ParseInt(whole, 10, 64)
	a.whole, a.fraction = n, fraction
	return a, err == nil
}

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}

func roman(s string) int64 {
	if s == "" || !romanRe.MatchString(s) {
		return 0
	}
	values, total := map[rune]int64{'I': 1, 'V': 5, 'X': 10}, int64(0)
	var last int64
	for _, r := range s {
		v := values[r]
		if total += v; last < v {
			total -= 2 * last
		}
		last = v
	}
	return total
}

func isYear(s string) bool {
	return len(s) == 4 && s >= "1000" && s <= "2099" && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

func allDigits(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
}

func at(words []word, i int) word {
	if i < 0 || i >= len(words) {
		return word{}
	}
	return words[i]
}

// before is the word that governs word i, empty when a sentence or a clause ends between them.
func before(words []word, i int) string {
	if w := at(words, i-1); !w.ends() {
		return w.low()
	}
	return ""
}

// next is the word that belongs to word i from the right.
func next(words []word, i int) word {
	if at(words, i).ends() {
		return word{}
	}
	return at(words, i+1)
}
