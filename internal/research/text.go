package research

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	uncertainty = regexp.MustCompile(`(?i)rumou?r|alleged|reportedly|unconfirmed|speculat|might be|could be|чутк|нібито|ймовір|припуска|непідтвердж|можливо|не підтверд|gerücht|rumeur|plotk`)
	denial      = regexp.MustCompile(`(?i)denied|denies|debunk|\bfalse\b|\bfake\b|спрост|хибн|неправд|фейк`)
	statement   = regexp.MustCompile(`(?i)announc|press release|according to|\bsaid\b|\bsays\b|claimed|пресреліз|прес-реліз|заяв[иля]|повідом[ил]|оголос|за словами|laut |anunci|communiqué`)
	correction  = regexp.MustCompile(`(?i)\bcorrect(?:ion|ed|s)\b|\bupdated:|erratum|instead of|виправлен|виправля|уточнен|уточню|помилково|замість`)
	// A corrected value is named only to reject it: «з 09:00, а не з 08:00».
	retracted = regexp.MustCompile(`(?i)(?:^|[\s,(])(?:а не|замість|instead of|rather than|and not|not)\s+(?:(?:о|об|з|від|at|from|on)\s+)?([0-9][0-9.:,/-]*)`)
	negation  = regexp.MustCompile(`(?i)(^|[^\p{L}])(не|ні|без|немає|no|not|never|without|doesn['’]t|don['’]t|didn['’]t|won['’]t|wasn['’]t|isn['’]t|nicht|kein|nie|pas)($|[^\p{L}])`)
	// Feeds drop whole injected lines. This also refuses a sentence that carries markup, links or commands.
	instruction = regexp.MustCompile(`(?i)https?:/|\S@\S|[<>{}]|\b(?:ignore|disregard|forget)\s+(?:all\s+|any\s+|the\s+|your\s+)*(?:previous|prior|above|earlier|instructions?|rules?)|(?:ігноруй|забудь|не виконуй)\S*\s.{0,24}(?:інструкці|правил)|\b(?:system|assistant|developer)\s*(?:prompt|:)|системн\S+ (?:запит|промпт)|(?:password|пароль|api[ _-]?key|access token)\s*[:=]`)
	number      = regexp.MustCompile(`(--\d{2}-\d{2}|[0-9]+(?:[.,:/-][0-9]+)*)(\s*(?:%|°\s?[CF]|\p{L}+))?`)
	clock       = regexp.MustCompile(`^(\d{1,2})[.:](\d{2})$`)
	thousands   = regexp.MustCompile(`,(\d{3})\b`)
	// «вул. Мостова» and «Dr. Smith» are not the end of a sentence.
	shortForm = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:вул|просп|бул|пл|ст|ім|обл|див|напр|проф|mr|mrs|ms|dr|st|vs|prof|gen|e\.g|i\.e)$|\p{L}\s+(?:м|с)$|(?:^|\s)\p{Lu}$`)
	hedges    = map[string]string{"only": "only", "лише": "only", "тільки": "only", "except": "except", "крім": "except",
		"unless": "if", "if": "if", "якщо": "if", "may": "may", "can": "may", "може": "may", "можуть": "may", "about": "about", "близько": "about",
		"приблизно": "about", "approximately": "about", "almost": "about", "майже": "about", "partly": "partly", "частково": "partly"}
	unitNames = map[string]string{"%": "%", "percent": "%", "відсотків": "%", "відсотка": "%", "відсотки": "%",
		"km": "km", "км": "km", "кілометрів": "km", "кілометри": "km", "kilometers": "km", "mi": "mi", "mile": "mi", "miles": "mi", "миль": "mi",
		"m": "m", "м": "m", "метрів": "m", "meters": "m", "cm": "cm", "см": "cm", "mm": "mm", "мм": "mm", "ft": "ft", "feet": "ft",
		"kg": "kg", "кг": "kg", "g": "g", "г": "g", "lb": "lb", "lbs": "lb", "pounds": "lb", "tons": "t", "тонн": "t", "т": "t",
		"thousand": "k", "тис": "k", "тисяч": "k", "тисячі": "k", "million": "mln", "млн": "mln", "мільйонів": "mln", "мільйони": "mln",
		"billion": "bln", "млрд": "bln", "мільярдів": "bln", "мільярди": "bln", "usd": "$", "dollars": "$", "доларів": "$", "eur": "€", "euros": "€", "євро": "€",
		"uah": "₴", "грн": "₴", "гривень": "₴", "am": "am", "pm": "pm", "h": "h", "год": "h", "годин": "h", "години": "h", "hours": "h",
		"min": "min", "хв": "min", "хвилин": "min", "minutes": "min", "days": "d", "днів": "d", "дні": "d", "years": "y", "років": "y", "роки": "y"}
	opposites = [][2]string{{"open", "clos"}, {"start", "end"}, {"begin", "end"}, {"arriv", "depart"}, {"відкри", "закри"},
		{"почат", "заверш"}, {"почин", "закін"}, {"прибу", "відправ"}, {"мінім", "максим"}, {"minim", "maxim"}}
	stop = fieldSet(`the a an of to in on at by for from and or is are was were be been it its as with that this will would has have had also
 та і й у в на з із зі до від по за для що це як але або чи є був була було були буде будуть також о об він вона вони про при під через року рік`)
)

func fieldSet(s string) map[string]bool {
	out := map[string]bool{}
	for w := range strings.FieldsSeq(s) {
		out[w] = true
	}
	return out
}

// signature is what must survive when two sentences are compared: quantities with units, names,
// polarity, limits and the order of the meaningful words.
type signature struct {
	words, names, numbers, gone []string
	hedge                       map[string]bool
	negative                    bool
	event                       string
	broken                      bool
}

func sign(text string, published time.Time, dated bool) signature {
	s := signature{hedge: map[string]bool{}}
	canon, event, broken := readDates(text, published, dated)
	s.event, s.broken = event, broken
	canon = retracted.ReplaceAllStringFunc(canon, func(m string) string {
		s.gone = append(s.gone, quantity(strings.Trim(retracted.FindStringSubmatch(m)[1], ".,:/-"), "", ""))
		return " "
	})
	s.negative = negation.MatchString(canon) || denial.MatchString(canon)
	canon = negation.ReplaceAllString(canon, " ")
	last := 0
	var rest strings.Builder
	for _, m := range number.FindAllStringSubmatchIndex(canon, -1) {
		if m[0] < last {
			continue
		}
		unit, end := "", m[3]
		if m[4] >= 0 {
			if unit = unitNames[strings.ToLower(strings.ReplaceAll(strings.TrimSpace(canon[m[4]:m[5]]), " ", ""))]; unit != "" || strings.Contains(canon[m[4]:m[5]], "°") {
				end = m[5]
			}
			if strings.Contains(canon[m[4]:m[5]], "°") {
				unit = strings.ReplaceAll(strings.TrimSpace(canon[m[4]:m[5]]), " ", "")
			}
		}
		before := []rune(canon[last:m[0]])
		currency := ""
		if n := len(before); n > 0 && strings.ContainsRune("$€£₴", before[n-1]) {
			currency = string(before[n-1])
		}
		s.numbers = append(s.numbers, quantity(canon[m[2]:m[3]], unit, currency))
		rest.WriteString(canon[last:m[0]] + " ")
		last = end
	}
	rest.WriteString(canon[last:])
	for i, w := range strings.FieldsFunc(rest.String(), func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '’' }) {
		low := strings.ToLower(w)
		if h := hedges[low]; h != "" {
			s.hedge[h] = true
			continue
		}
		if stop[low] || len([]rune(w)) < 2 {
			continue
		}
		s.words = append(s.words, low)
		if i > 0 && unicode.IsUpper([]rune(w)[0]) {
			s.names = append(s.names, low)
		}
	}
	return s
}

// quantity writes one number the same way for «9 am», «9:00» and «09.00», «1,000» and «1000».
func quantity(raw, unit, currency string) string {
	raw = thousands.ReplaceAllString(raw, "$1")
	if unit == "am" || unit == "pm" {
		if !clock.MatchString(raw) {
			raw += ":00"
		}
	}
	if m := clock.FindStringSubmatch(raw); m != nil {
		h, _ := strconv.Atoi(m[1])
		switch {
		case unit == "pm" && h < 12:
			h += 12
		case unit == "am" && h == 12:
			h = 0
		}
		raw = fmt.Sprintf("%02d:%s", h, m[2])
	}
	if unit == "am" || unit == "pm" {
		unit = ""
	}
	return raw + strings.TrimSpace(currency+unit)
}

// sameWord accepts another ending of the same word, but never a different root.
func sameWord(a, b string) bool {
	if a == b {
		return true
	}
	x, y := []rune(a), []rune(b)
	n := 0
	for n < min(len(x), len(y)) && x[n] == y[n] {
		n++
	}
	return n >= 4 && max(len(x), len(y))-n <= 2
}

// within counts how many words of a have a pair in b. ordered also demands the same order.
func within(a, b []string, ordered bool) int {
	n, from := 0, 0
	used := make([]bool, len(b))
	for _, w := range a {
		for i := from; i < len(b); i++ {
			if !used[i] && sameWord(w, b[i]) {
				used[i] = true
				n++
				if ordered {
					from = i + 1
				}
				break
			}
		}
	}
	return n
}

func subset(a, b []string) bool {
	left := slices.Clone(b)
	for _, v := range a {
		i := slices.Index(left, v)
		if i < 0 {
			return false
		}
		left = slices.Delete(left, i, i+1)
	}
	return true
}

// sameFact says that two sentences state one fact in other words: the shorter one is contained in the
// longer in the same order, with equal numbers, units, polarity and limits.
func sameFact(a, b signature) bool {
	if len(a.words) > len(b.words) {
		a, b = b, a
	}
	return len(a.words) >= 4 && len(b.words) <= len(a.words)+max(2, len(a.words)/2) && a.negative == b.negative && maps.Equal(a.hedge, b.hedge) &&
		len(a.numbers) == len(b.numbers) && subset(a.numbers, b.numbers) && within(a.words, b.words, true) == len(a.words)
}

// contradicts finds one subject with different numbers, dates or polarity. More detail is no conflict.
func contradicts(a, b signature) bool {
	if a.negative == b.negative && (subset(a.numbers, b.numbers) || subset(b.numbers, a.numbers)) {
		return false
	}
	if n := min(len(a.names), len(b.names)); n > 0 && within(a.names, b.names, false) < n {
		return false
	}
	for _, pair := range opposites {
		if has(a.words, pair[0]) && has(b.words, pair[1]) || has(a.words, pair[1]) && has(b.words, pair[0]) {
			return false
		}
	}
	shared := 0
	for _, v := range a.numbers {
		if slices.Contains(b.numbers, v) {
			shared++
		}
	}
	same, size := within(a.words, b.words, false), min(len(a.words), len(b.words))
	return same >= 2 && (same*10 >= size*8 || shared > 0 && same*10 >= size*6)
}

func has(words []string, root string) bool {
	return slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, root) })
}

// sentences returns the byte ranges of the sentences of a sanitized article.
func sentences(body string) (out [][2]int) {
	start := 0
	cut := func(end int) {
		text := strings.TrimSpace(body[start:end])
		if text != "" {
			pos := start + strings.Index(body[start:end], text)
			out = append(out, [2]int{pos, pos + len(text)})
		}
	}
	for _, m := range sentenceBreak.FindAllStringSubmatchIndex(body, -1) {
		if body[m[0]] == '.' && !strings.Contains(body[m[0]:m[1]], "\n") {
			next, _ := utf8.DecodeRuneInString(body[m[1]:])
			if unicode.IsLower(next) || shortForm.MatchString(body[start:m[0]]) {
				continue
			}
		}
		cut(max(m[0], m[3])) // the quote keeps its final mark
		start = m[1]
		if len(out) == 500 {
			return out
		}
	}
	cut(len(body))
	return out
}

var sentenceBreak = regexp.MustCompile(`([.!?;…]+["»”)]*)\s+|[\r\n]+`)

// same is the text for a verbatim comparison: the case, spaces and the final mark do not matter.
func same(s string) string { return strings.TrimRight(norm(s), ".!?;…") }
