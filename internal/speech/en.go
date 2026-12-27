package speech

import (
	"slices"
	"strings"
)

type english struct{ british bool }

var (
	enOnes = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
	enTens = strings.Fields("- - twenty thirty forty fifty sixty seventy eighty ninety")
	enOrd  = map[string]string{"one": "first", "two": "second", "three": "third", "five": "fifth", "eight": "eighth", "nine": "ninth", "twelve": "twelfth"}

	enMonths = strings.Fields("january february march april may june july august september october november december")
	enYear   = setOf("in since by from until till of during before after around early late mid spring summer autumn fall winter circa and to")
	enUnits  = map[string][2]string{"%": {"percent", "percent"}, "km": {"kilometer", "kilometers"}, "m": {"meter", "meters"}, "cm": {"centimeter", "centimeters"},
		"mm": {"millimeter", "millimeters"}, "kg": {"kilogram", "kilograms"}, "g": {"gram", "grams"}, "km/h": {"kilometer per hour", "kilometers per hour"},
		"mph": {"mile per hour", "miles per hour"}, "ft": {"foot", "feet"}, "lb": {"pound", "pounds"}, "lbs": {"pound", "pounds"}, "°": {"degree", "degrees"},
		"°c": {"degree Celsius", "degrees Celsius"}, "°f": {"degree Fahrenheit", "degrees Fahrenheit"}, "$": {"dollar", "dollars"}, "€": {"euro", "euros"},
		"£": {"pound", "pounds"}, "gb": {"gigabyte", "gigabytes"}, "mb": {"megabyte", "megabytes"}, "tb": {"terabyte", "terabytes"}, "kw": {"kilowatt", "kilowatts"},
		"km²": {"square kilometer", "square kilometers"}, "m²": {"square meter", "square meters"}, "min": {"minute", "minutes"}, "sec": {"second", "seconds"},
		"k": {"thousand", "thousand"}, "x": {"times", "times"}}
	enBig   = setOf("hundred thousand million billion trillion")
	enShort = map[string]string{"vs": "versus", "etc": "et cetera", "e.g": "for example", "i.e": "that is", "dr": "Doctor", "mr": "Mister", "mrs": "Missis",
		"approx": "approximately", "km/h": "kilometers per hour", "&": "and"}
)

func (e english) say(words []word, i int) []string {
	w, prev, after := words[i], before(words, i), next(words, i)
	core, low := w.core, w.low()
	month := func(s string) bool { return slices.Contains(enMonths, s) }
	switch {
	case low == "no" && strings.HasPrefix(w.tail, ".") && allDigits(at(words, i+1).core):
		return []string{"number", enCardinal(atoi(at(words, i+1).core))}
	case enShort[low] != "" && (low == "km/h" || low == "vs" || low == "&" || strings.HasPrefix(w.tail, ".")):
		return []string{enShort[low]}
	case clockRe.MatchString(core):
		return []string{enClock(core, after.low())}
	case rangeRe.MatchString(core):
		return e.span(core, after)
	case isoRe.MatchString(core):
		m := isoRe.FindStringSubmatch(core)
		return []string{title(enMonths[atoi(m[2])-1]) + " " + enOrdinal(atoi(m[3])) + ", " + enYearWords(atoi(m[1]))}
	case allDigits(core) && len(core) <= 2 && atoi(core) >= 1 && atoi(core) <= 31 && month(prev) && enBig[after.low()] == false:
		return []string{enOrdinal(atoi(core))}
	case allDigits(core) && len(core) <= 2 && atoi(core) >= 1 && atoi(core) <= 31 && month(after.low()):
		return []string{"the " + enOrdinal(atoi(core)) + " of"}
	case isYear(core) && core >= "1100" && (enYear[prev] || month(prev) || month(at(words, i-2).low()) || w.ends() && prev == "" || after.core == "" && core >= "1500") && !enBig[after.low()]:
		return []string{enYearWords(atoi(core))}
	case suffixRe.MatchString(core):
		m := suffixRe.FindStringSubmatch(core)
		switch strings.ToLower(m[2]) {
		case "st", "nd", "rd", "th":
			return []string{enOrdinal(atoi(m[1]))}
		case "s":
			if isYear(m[1]) && atoi(m[1])%10 == 0 { // the 1990s
				return []string{plural(enYearWords(atoi(m[1])))}
			}
		}
	}
	return enAmount(words, i, after)
}

func title(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func plural(s string) string {
	if rest, ok := strings.CutSuffix(s, "y"); ok {
		return rest + "ies"
	}
	return s + "s"
}

func enClock(core, after string) string {
	h, m, _ := strings.Cut(core, ":")
	hours, minutes := enCardinal(atoi(h)), atoi(m)
	switch {
	case minutes == 0 && (after == "am" || after == "pm" || strings.HasPrefix(after, "a.m") || strings.HasPrefix(after, "p.m") || after == "o'clock"):
		return hours
	case minutes == 0 && atoi(h) >= 1 && atoi(h) <= 12:
		return hours + " o'clock"
	case minutes == 0:
		return hours + " hundred"
	case minutes < 10:
		return hours + " oh " + enCardinal(minutes)
	}
	return hours + " " + enCardinal(minutes)
}

func (english) span(core string, after word) []string {
	m := rangeRe.FindStringSubmatch(core)
	if clockRe.MatchString(m[1]) && clockRe.MatchString(m[2]) {
		return []string{enClock(m[1], "am") + " to " + enClock(m[2], after.low())}
	}
	if isYear(m[1]) && isYear(m[2]) {
		return []string{enYearWords(atoi(m[1])) + " to " + enYearWords(atoi(m[2]))}
	}
	a, okA := readAmount(m[1], ",")
	b, okB := readAmount(m[2], ",")
	if !okA || !okB {
		return nil
	}
	said := enNumber(a) + " to " + enNumber(b)
	if u, ok := enUnits[after.low()]; ok {
		return []string{said, u[1]}
	}
	return []string{said}
}

func enAmount(words []word, i int, after word) []string {
	a, ok := readAmount(words[i].core, ",")
	if !ok {
		return nil
	}
	said := map[string]string{"-": "minus ", "+": "plus "}[a.signed] + enNumber(a)
	form := 1
	if a.whole == 1 && a.fraction == "" {
		form = 0
	}
	if a.unit != "" {
		u, ok := enUnits[a.unit]
		if !ok {
			return nil
		}
		if strings.Contains("$€£", a.unit) && enBig[after.low()] { // «$5 million»
			return []string{said, after.core + " " + u[1]}
		}
		return []string{said + " " + u[form]}
	}
	if u, ok := enUnits[after.low()]; ok && after.low() != "x" && after.low() != "k" {
		return []string{said, u[form]}
	}
	return []string{said}
}

func enNumber(a amount) string {
	out := enCardinal(a.whole)
	if a.fraction != "" {
		out += " point"
		for _, d := range a.fraction {
			out += " " + enOnes[d-'0']
		}
	}
	return out
}

func enCardinal(n int64) string {
	if n < 20 {
		return enOnes[n]
	}
	var out []string
	for _, s := range []struct {
		size int64
		name string
	}{{1e9, "billion"}, {1e6, "million"}, {1e3, "thousand"}, {100, "hundred"}} {
		if k := n / s.size; k > 0 {
			out = append(out, enCardinal(k), s.name)
			n %= s.size
		}
	}
	switch {
	case n >= 20 && n%10 > 0:
		out = append(out, enTens[n/10]+"-"+enOnes[n%10])
	case n >= 20:
		out = append(out, enTens[n/10])
	case n > 0:
		out = append(out, enOnes[n])
	}
	return strings.Join(out, " ")
}

func enOrdinal(n int64) string {
	said := enCardinal(n)
	cut := strings.LastIndexAny(said, " -") + 1
	head, last := said[:cut], said[cut:]
	switch {
	case enOrd[last] != "":
		return head + enOrd[last]
	case strings.HasSuffix(last, "y"):
		return head + strings.TrimSuffix(last, "y") + "ieth"
	}
	return head + last + "th"
}

// enYearWords reads a year in pairs: twenty twenty-four, nineteen oh five, nineteen hundred.
func enYearWords(n int64) string {
	head, tail := n/100, n%100
	switch {
	case n%1000 < 10 && n >= 2000 || n < 1100:
		return enCardinal(n)
	case tail == 0:
		return enCardinal(head) + " hundred"
	case tail < 10:
		return enCardinal(head) + " oh " + enCardinal(tail)
	}
	return enCardinal(head) + " " + enCardinal(tail)
}
