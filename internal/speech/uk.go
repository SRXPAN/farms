package speech

import (
	"slices"
	"strings"
)

type ukrainian struct{}

var (
	ukGen = setOf("до від близько після без біля протягом впродовж більше менше з із зі")
	ukLoc = setOf("у в на о об")

	ukShort = map[string]string{"т.д": "так далі", "т.п": "тому подібне", "ін": "інші", "див": "дивіться", "напр": "наприклад", "вул": "вулиця", "просп": "проспект",
		"грн": "гривень", "тис": "тисяч", "млн": "мільйонів", "млрд": "мільярдів", "км/год": "кілометрів на годину", "&": "і"}
	ukYearEnd = map[string]string{"року": "ого", "р": "ого", "році": "ому", "рік": "ий", "роком": "им", "роки": "ий", "рр": "ий", "років": "ого"}
	ukSuffix  = map[string]string{"й": "ий", "ий": "ий", "ій": "ій", "а": "а", "я": "а", "та": "а", "тя": "а", "е": "е", "є": "е", "те": "е", "го": "ого", "ого": "ого",
		"му": "ому", "ому": "ому", "ї": "ої", "ої": "ої", "у": "у", "ту": "у", "х": "их", "их": "их", "ті": "і", "і": "і", "м": "им", "им": "им"}
)

func (ukrainian) say(words []word, i int) []string {
	w, prev, after := words[i], before(words, i), next(words, i)
	core, low := w.core, w.low()
	switch {
	case core == "№" && allDigits(after.core):
		return []string{"номер", ukCardinal(atoi(after.core), masc, nom)}
	case strings.HasPrefix(core, "№") && allDigits(core[len("№"):]):
		return []string{"номер " + ukCardinal(atoi(core[len("№"):]), masc, nom)}
	case clockRe.MatchString(core):
		return ukClock(core, prev)
	case rangeRe.MatchString(core):
		return ukRange(core, prev, after)
	case dayRe.MatchString(core):
		m := dayRe.FindStringSubmatch(core)
		return []string{ukOrdinal(atoi(m[1]), "ого") + " " + ukMonths[atoi(m[2])-1] + " " + ukOrdinal(atoi(m[3]), "ого") + " року"}
	case allDigits(core) && slices.Contains(ukMonths, after.low()):
		return []string{ukOrdinal(atoi(core), "ого")}
	case isYear(core):
		if says := ukYear(core, prev, after); says != nil {
			return says
		}
	case roman(core) > 0 && (strings.HasPrefix(after.low(), "століт") || after.low() == "ст"):
		end := map[string]string{"століття": "ого", "ст": "ого", "столітті": "ому", "століттю": "ому"}[after.low()]
		if after.low() == "століття" && !ukGen[prev] && prev != "початок" && prev != "кінець" && prev != "половина" && prev != "половини" && prev != "початку" && prev != "кінця" {
			end = "е"
		}
		if after.low() == "ст" {
			return []string{ukOrdinal(roman(core), "ого"), "століття"}
		}
		return []string{ukOrdinal(roman(core), end)}
	case suffixRe.MatchString(core):
		m := suffixRe.FindStringSubmatch(core)
		if end := ukSuffix[strings.ToLower(m[2])]; end != "" && ukUnits[strings.ToLower(m[2])].one == "" {
			return []string{ukOrdinal(atoi(m[1]), end)}
		}
	case low == "т" && strings.HasPrefix(w.tail, ".") && ukShort["т."+at(words, i+1).low()] != "":
		return strings.Fields(ukShort["т."+at(words, i+1).low()])
	case low == "ст" && strings.HasPrefix(w.tail, "."):
		return []string{"століття"}
	case ukShort[low] != "" && (low == "км/год" || low == "&" || strings.HasPrefix(w.tail, ".")):
		return []string{ukShort[low]}
	case low == "м" && strings.HasPrefix(w.tail, ".") && after.core == "" && startsUpper(at(words, i+1).core):
		if form := map[string]string{"у": "місті", "в": "місті", "до": "міста", "з": "міста", "із": "міста", "від": "міста"}[prev]; form != "" {
			return []string{form}
		}
		return []string{"місто"}
	}
	return ukAmount(words, i, prev)
}

// ukYear decides whether four digits are a year and in which case.
func ukYear(core, prev string, after word) []string {
	n := atoi(core)
	if end := ukYearEnd[after.low()]; end != "" {
		if after.low() == "років" && prev == "" {
			return nil // «1500 років» is an age
		}
		full := map[string]string{"р": "року", "рр": "роки"}[after.low()]
		if full == "" {
			return []string{ukOrdinal(n, end)}
		}
		return []string{ukOrdinal(n, end), full}
	}
	if n < 1500 || after.core != "" && !startsWithVerb(after.low()) {
		return nil
	}
	switch {
	case prev == "у" || prev == "в":
		return []string{ukOrdinal(n, "ому") + " році"}
	case ukGen[prev]:
		return []string{ukOrdinal(n, "ого") + " року"}
	}
	return nil
}

// startsWithVerb is a careful guess: a past tense after a year means that nothing is counted.
func startsWithVerb(s string) bool {
	return strings.HasSuffix(s, "ла") || strings.HasSuffix(s, "ли") || strings.HasSuffix(s, "ло") || strings.HasSuffix(s, "вся") || strings.HasSuffix(s, "лася") || strings.HasSuffix(s, "лися") || strings.HasSuffix(s, "лось")
}

// ukClock says the time as people do: «о дев'ятій», «з дев'ятої», «дев'ята тридцять».
func ukClock(core, prev string) []string {
	h, m, _ := strings.Cut(core, ":")
	end := "а"
	switch {
	case prev == "о" || prev == "об":
		end = "ій"
	case ukGen[prev]:
		end = "ої"
	case prev == "на" || prev == "в" || prev == "у":
		end = "у"
	}
	out := ukOrdinal(atoi(h), end)
	switch minutes := atoi(m); {
	case minutes == 0:
	case minutes < 10:
		out += " нуль " + ukCardinal(minutes, fem, nom)
	default:
		out += " " + ukCardinal(minutes, fem, nom)
	}
	return []string{out}
}

func ukRange(core, prev string, after word) []string {
	m := rangeRe.FindStringSubmatch(core)
	if clockRe.MatchString(m[1]) && clockRe.MatchString(m[2]) {
		from := ukClock(m[1], "з")[0]
		if !ukGen[prev] {
			from = "з " + from
		}
		return []string{from + " до " + ukClock(m[2], "до")[0]}
	}
	a, okA := readAmount(m[1], " ")
	b, okB := readAmount(m[2], " ")
	if !okA || !okB || a.fraction != "" || b.fraction != "" {
		return nil
	}
	if end := ukYearEnd[after.low()]; end != "" && isYear(m[1]) && isYear(m[2]) {
		return []string{ukOrdinal(a.whole, end) + " " + ukOrdinal(b.whole, end)}
	}
	unit, short := ukUnits[after.low()]
	g := ukGenderOf(b.whole, after.low())
	if short {
		g = unit.gender
	}
	said := ukCardinal(a.whole, g, gen) + " до " + ukCardinal(b.whole, g, gen)
	if !ukGen[prev] {
		said = "від " + said
	}
	if short {
		return append([]string{said}, unit.after(b.whole, gen))
	}
	return []string{ukCardinal(a.whole, g, nom) + " " + ukCardinal(b.whole, g, nom)}
}

// ukGenderOf guesses the gender of a counted word from its ending and a short list.
func ukGenderOf(n int64, counted string) ukGender {
	switch n % 10 {
	case 1:
		if strings.HasSuffix(counted, "а") || strings.HasSuffix(counted, "я") {
			return fem
		}
		if strings.HasSuffix(counted, "о") || strings.HasSuffix(counted, "е") {
			return neut
		}
	case 2:
		if ukFeminine[strings.ReplaceAll(counted, "’", "'")] {
			return fem
		}
	}
	return masc
}

// ukAmount says a number together with its unit, which may stand next to it or in the next word.
func ukAmount(words []word, i int, prev string) []string {
	w, n := words[i], 1
	core := w.core
	// «10 000» is one number written in two words.
	for allDigits(core) && len(at(words, i+n).core) == 3 && allDigits(at(words, i+n).core) && !at(words, i+n-1).ends() && len(w.core) <= 3 && w.core != "0" {
		core += at(words, i+n).core
		n++
	}
	a, ok := readAmount(core, " ")
	if !ok {
		return nil
	}
	follow := next(words, i+n-1)
	unit, near := ukUnits[a.unit]
	if a.unit != "" && !near {
		return nil
	}
	apart := false
	if !near {
		if unit, apart = ukUnits[follow.low()]; apart && follow.low() == "м" && strings.HasPrefix(follow.tail, ".") && startsUpper(at(words, i+n+1).core) {
			apart = false // «5 м. Київ» is not a length
		}
	}
	c := nom
	if ukGen[prev] && prev != "з" && prev != "із" && prev != "зі" {
		c = gen
	}
	if (prev == "на" || prev == "за" || prev == "через") && a.whole%10 == 1 {
		c = acc
	}
	g := ukGenderOf(a.whole, follow.low())
	if near || apart {
		g = unit.gender
	}
	said := map[string]string{"-": "мінус ", "+": "плюс "}[a.signed]
	if a.fraction != "" {
		said += ukFraction(a)
	} else {
		said += ukCardinal(a.whole, g, c)
	}
	name := unit.after(a.whole, c)
	if a.fraction != "" {
		name = unit.part
	}
	if near {
		said += " " + name
		if money, big := ukUnits[follow.low()]; big && strings.Contains("тис млн млрд", follow.low()) && strings.Contains("$€£₴", a.unit) { // «$5 млн»
			out := spread(strings.TrimSuffix(said, " "+name), n)
			return append(out, money.after(a.whole, c)+" "+unit.many)
		}
		return spread(said, n)
	}
	out := spread(said, n)
	if apart && out != nil {
		return append(out, name)
	}
	return out
}

func ukFraction(a amount) string {
	parts := map[int][2]string{1: {"десята", "десятих"}, 2: {"сота", "сотих"}, 3: {"тисячна", "тисячних"}}
	names, ok := parts[len(a.fraction)]
	if !ok {
		var digits []string
		for _, d := range a.fraction {
			digits = append(digits, ukOnes[d-'0'])
		}
		return ukCardinal(a.whole, fem, nom) + " кома " + strings.Join(digits, " ")
	}
	whole := "цілих"
	if a.whole%10 == 1 && a.whole%100 != 11 {
		whole = "ціла"
	}
	k := atoi(a.fraction)
	name := names[1]
	if k%10 == 1 && k%100 != 11 {
		name = names[0]
	}
	return ukCardinal(a.whole, fem, nom) + " " + whole + " " + ukCardinal(k, fem, nom) + " " + name
}
