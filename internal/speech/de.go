package speech

import (
	"slices"
	"strings"
	"unicode"
)

type german struct{}

var (
	deOnes = strings.Fields("null eins zwei drei vier fünf sechs sieben acht neun zehn elf zwölf dreizehn vierzehn fünfzehn sechzehn siebzehn achtzehn neunzehn")
	deTens = strings.Fields("- - zwanzig dreißig vierzig fünfzig sechzig siebzig achtzig neunzig")
	deOrd  = map[int64]string{1: "erst", 3: "dritt", 7: "siebt", 8: "acht"}

	deMonths = strings.Fields("januar februar märz april mai juni juli august september oktober november dezember")
	deUnits  = map[string]string{"%": "Prozent", "km": "Kilometer", "m": "Meter", "cm": "Zentimeter", "mm": "Millimeter", "kg": "Kilogramm", "g": "Gramm", "l": "Liter",
		"km/h": "Kilometer pro Stunde", "°": "Grad", "°c": "Grad Celsius", "€": "Euro", "$": "Dollar", "£": "Pfund", "gb": "Gigabyte", "mb": "Megabyte",
		"kw": "Kilowatt", "km²": "Quadratkilometer", "m²": "Quadratmeter", "min": "Minuten", "std": "Stunden", "sek": "Sekunden"}
	deShort = map[string]string{"z.b": "zum Beispiel", "d.h": "das heißt", "u.a": "unter anderem", "usw": "und so weiter", "bzw": "beziehungsweise", "ca": "circa",
		"nr": "Nummer", "dr": "Doktor", "str": "Straße", "mio": "Millionen", "mrd": "Milliarden", "km/h": "Kilometer pro Stunde", "€": "Euro", "$": "Dollar", "%": "Prozent", "&": "und", "bspw": "beispielsweise"}
	deDative = setOf("am vom zum im dem den bis ab seit")
	deArt    = setOf("der die das")
)

func (german) say(words []word, i int) []string {
	w, prev, after := words[i], before(words, i), next(words, i)
	core, low := w.core, w.low()
	follow := at(words, i+1)
	switch {
	case strings.HasPrefix(w.tail, ".") && deShort[low+"."+follow.low()] != "" && strings.HasPrefix(follow.tail, "."): // «z. B.»
		return strings.Fields(deShort[low+"."+follow.low()])[:2]
	case deShort[low] != "" && (!strings.ContainsFunc(low, unicode.IsLetter) || low == "km/h" || strings.HasPrefix(w.tail, ".")):
		return []string{deShort[low]}
	case clockRe.MatchString(core):
		h, m, _ := strings.Cut(core, ":")
		if after.low() == "uhr" {
			if atoi(m) == 0 {
				return []string{deHour(atoi(h)), "Uhr"}
			}
			return []string{deHour(atoi(h)) + " Uhr", deCardinal(atoi(m))}
		}
		return []string{deClock(core)}
	case rangeRe.MatchString(core):
		return deRange(core, after)
	case dayRe.MatchString(core):
		m := dayRe.FindStringSubmatch(core)
		return []string{deOrdinal(atoi(m[1]), deEnd(prev)) + " " + title(deMonths[atoi(m[2])-1]) + " " + deYearWords(atoi(m[3]))}
	case allDigits(core) && len(core) <= 2 && strings.HasPrefix(w.tail, ".") && slices.Contains(deMonths, follow.low()):
		return []string{deOrdinal(atoi(core), deEnd(prev)), follow.core}
	case isYear(core) && core >= "1100" && (prev == "" || prev == "jahr" || prev == "jahre" || prev == "seit" || prev == "in" || prev == "ab" || prev == "bis" || prev == "von" ||
		prev == "um" || slices.Contains(deMonths, prev)) && !counted(after):
		return []string{deYearWords(atoi(core))}
	}
	return deAmount(words, i, after)
}

// counted reports a noun behind a number: German nouns start with a capital letter.
func counted(after word) bool {
	return startsUpper(after.core)
}

func deEnd(prev string) string {
	switch {
	case deDative[prev]:
		return "en"
	case deArt[prev]:
		return "e"
	}
	return "er"
}

func deHour(h int64) string {
	if h == 1 {
		return "ein"
	}
	return deCardinal(h)
}

func deClock(core string) string {
	h, m, _ := strings.Cut(core, ":")
	out := deHour(atoi(h)) + " Uhr"
	if atoi(m) > 0 {
		out += " " + deCardinal(atoi(m))
	}
	return out
}

func deRange(core string, after word) []string {
	m := rangeRe.FindStringSubmatch(core)
	if clockRe.MatchString(m[1]) && clockRe.MatchString(m[2]) {
		if after.low() == "uhr" && strings.HasSuffix(m[2], ":00") {
			return []string{deClock(m[1]) + " bis " + deHour(atoi(m[2][:2])), "Uhr"}
		}
		return []string{deClock(m[1]) + " bis " + deClock(m[2])}
	}
	if isYear(m[1]) && isYear(m[2]) {
		return []string{deYearWords(atoi(m[1])) + " bis " + deYearWords(atoi(m[2]))}
	}
	a, okA := readAmount(m[1], ".")
	b, okB := readAmount(m[2], ".")
	if !okA || !okB {
		return nil
	}
	return []string{deNumber(a) + " bis " + deNumber(b)}
}

func deAmount(words []word, i int, after word) []string {
	a, ok := readAmount(words[i].core, ".")
	if !ok {
		return nil
	}
	said := map[string]string{"-": "minus ", "+": "plus "}[a.signed] + deNumber(a)
	unit, near := deUnits[a.unit]
	if a.unit != "" && !near {
		return nil
	}
	name, apart := deUnits[after.low()]
	if near || apart || counted(after) {
		if a.whole == 1 && a.fraction == "" {
			said = strings.TrimSuffix(said, "eins") + "ein"
		}
	}
	switch {
	case near && (after.low() == "millionen" || after.low() == "milliarden"):
		return []string{said, after.core + " " + unit}
	case near:
		return []string{said + " " + unit}
	case apart:
		return []string{said, name}
	}
	return []string{said}
}

func deNumber(a amount) string {
	out := deCardinal(a.whole)
	if a.fraction != "" {
		out += " Komma"
		for _, d := range a.fraction {
			out += " " + deOnes[d-'0']
		}
	}
	return out
}

func deCardinal(n int64) string {
	switch {
	case n < 20:
		return deOnes[n]
	case n < 100:
		if n%10 == 0 {
			return deTens[n/10]
		}
		return deJoin(n%10) + "und" + deTens[n/10]
	case n < 1000:
		return deJoin(n/100) + "hundert" + deRest(n%100)
	case n < 1e6:
		return deJoin(n/1000) + "tausend" + deRest(n%1000)
	}
	size, one, many := int64(1e6), "eine Million", "Millionen"
	if n >= 1e9 {
		size, one, many = 1e9, "eine Milliarde", "Milliarden"
	}
	out := one
	if n/size > 1 {
		out = deCardinal(n/size) + " " + many
	}
	if n%size > 0 {
		out += " " + deCardinal(n%size)
	}
	return out
}

// deJoin is a number inside a longer word: einundzwanzig, einhundert.
func deJoin(n int64) string {
	return strings.TrimSuffix(deCardinal(n), "s") + map[bool]string{true: "s", false: ""}[n%100 == 6]
}

func deRest(n int64) string {
	if n == 0 {
		return ""
	}
	return deCardinal(n)
}

func deOrdinal(n int64, end string) string {
	if stem := deOrd[n]; stem != "" {
		return stem + end
	}
	if n < 20 {
		return deCardinal(n) + "t" + end
	}
	return deCardinal(n) + "st" + end
}

func deYearWords(n int64) string {
	if n < 1100 || n >= 2000 {
		return deCardinal(n)
	}
	return deCardinal(n/100) + "hundert" + deRest(n%100)
}
