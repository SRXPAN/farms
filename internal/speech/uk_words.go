package speech

import "strings"

// Ukrainian numerals. A number takes the case and the gender of the words around it.

type ukCase int

const (
	nom ukCase = iota
	gen
	loc
	acc // differs from nom only for the feminine one
)

type ukGender int

const (
	masc ukGender = iota
	fem
	neut
)

var (
	ukOnes = []string{"нуль", "один", "два", "три", "чотири", "п'ять", "шість", "сім", "вісім", "дев'ять", "десять", "одинадцять", "дванадцять",
		"тринадцять", "чотирнадцять", "п'ятнадцять", "шістнадцять", "сімнадцять", "вісімнадцять", "дев'ятнадцять"}
	ukTens     = []string{"", "", "двадцять", "тридцять", "сорок", "п'ятдесят", "шістдесят", "сімдесят", "вісімдесят", "дев'яносто"}
	ukHundreds = []string{"", "сто", "двісті", "триста", "чотириста", "п'ятсот", "шістсот", "сімсот", "вісімсот", "дев'ятсот"}

	ukOnesGen = []string{"нуля", "одного", "двох", "трьох", "чотирьох", "п'яти", "шести", "семи", "восьми", "дев'яти", "десяти", "одинадцяти", "дванадцяти",
		"тринадцяти", "чотирнадцяти", "п'ятнадцяти", "шістнадцяти", "сімнадцяти", "вісімнадцяти", "дев'ятнадцяти"}
	ukTensGen     = []string{"", "", "двадцяти", "тридцяти", "сорока", "п'ятдесяти", "шістдесяти", "сімдесяти", "вісімдесяти", "дев'яноста"}
	ukHundredsGen = []string{"", "ста", "двохсот", "трьохсот", "чотирьохсот", "п'ятисот", "шестисот", "семисот", "восьмисот", "дев'ятисот"}

	// Stems of the ordinals. The third is the only soft one.
	ukOrdOnes = []string{"нульов", "перш", "друг", "трет", "четверт", "п'ят", "шост", "сьом", "восьм", "дев'ят", "десят", "одинадцят", "дванадцят",
		"тринадцят", "чотирнадцят", "п'ятнадцят", "шістнадцят", "сімнадцят", "вісімнадцят", "дев'ятнадцят"}
	ukOrdTens     = []string{"", "", "двадцят", "тридцят", "сороков", "п'ятдесят", "шістдесят", "сімдесят", "вісімдесят", "дев'яност"}
	ukOrdHundreds = []string{"", "сот", "двохсот", "трьохсот", "чотирьохсот", "п'ятисот", "шестисот", "семисот", "восьмисот", "дев'ятисот"}

	ukMonths = strings.Fields("січня лютого березня квітня травня червня липня серпня вересня жовтня листопада грудня")
)

// ukUnit is a counted thing: 1, 2–4 and 5 of it, a part of it, and its gender.
type ukUnit struct {
	one, few, many, part string
	gender               ukGender
}

var ukScales = []struct {
	size int64
	unit ukUnit
}{
	{1e9, ukUnit{"мільярд", "мільярди", "мільярдів", "мільярда", masc}},
	{1e6, ukUnit{"мільйон", "мільйони", "мільйонів", "мільйона", masc}},
	{1e3, ukUnit{"тисяча", "тисячі", "тисяч", "тисячі", fem}},
}

var ukUnits = map[string]ukUnit{
	"%":   {"відсоток", "відсотки", "відсотків", "відсотка", masc},
	"км":  {"кілометр", "кілометри", "кілометрів", "кілометра", masc},
	"м":   {"метр", "метри", "метрів", "метра", masc},
	"см":  {"сантиметр", "сантиметри", "сантиметрів", "сантиметра", masc},
	"мм":  {"міліметр", "міліметри", "міліметрів", "міліметра", masc},
	"кг":  {"кілограм", "кілограми", "кілограмів", "кілограма", masc},
	"г":   {"грам", "грами", "грамів", "грама", masc},
	"т":   {"тонна", "тонни", "тонн", "тонни", fem},
	"л":   {"літр", "літри", "літрів", "літра", masc},
	"год": {"година", "години", "годин", "години", fem},
	"хв":  {"хвилина", "хвилини", "хвилин", "хвилини", fem},
	"с":   {"секунда", "секунди", "секунд", "секунди", fem},
	"сек": {"секунда", "секунди", "секунд", "секунди", fem},
	"грн": {"гривня", "гривні", "гривень", "гривні", fem},
	"₴":   {"гривня", "гривні", "гривень", "гривні", fem},
	"$":   {"долар", "долари", "доларів", "долара", masc},
	"€":   {"євро", "євро", "євро", "євро", masc},
	"£":   {"фунт", "фунти", "фунтів", "фунта", masc},
	"°":   {"градус", "градуси", "градусів", "градуса", masc},
	"°c":  {"градус Цельсія", "градуси Цельсія", "градусів Цельсія", "градуса Цельсія", masc},
	"тис": ukScales[2].unit, "млн": ukScales[1].unit, "млрд": ukScales[0].unit,
	"км/год": {"кілометр на годину", "кілометри на годину", "кілометрів на годину", "кілометра на годину", masc},
	"м/с":    {"метр на секунду", "метри на секунду", "метрів на секунду", "метра на секунду", masc},
	"гб":     {"гігабайт", "гігабайти", "гігабайтів", "гігабайта", masc},
	"мб":     {"мегабайт", "мегабайти", "мегабайтів", "мегабайта", masc},
	"тб":     {"терабайт", "терабайти", "терабайтів", "терабайта", masc},
	"квт":    {"кіловат", "кіловати", "кіловатів", "кіловата", masc},
	"км²":    {"квадратний кілометр", "квадратні кілометри", "квадратних кілометрів", "квадратного кілометра", masc},
	"м²":     {"квадратний метр", "квадратні метри", "квадратних метрів", "квадратного метра", masc},
}

// ukFeminine lists counted words in the plural whose gender the ending does not show.
var ukFeminine = setOf(`хвилини години секунди тисячі гривні машини жінки дівчини книги країни причини сторони частини речі ночі руки ноги
 карти зупинки версії гри ігри місії доби тонни копії картини вулиці станції лінії події історії людини тварини риби планети ракети
 команди сцени кнопки помилки спроби перемоги поразки серії сторінки схеми дороги річки гори зими весни осені неділі середи п'ятниці
 області громади лікарні школи бібліотеки будівлі квартири кімнати стіни двері ями калюжі подруги сестри доньки мови букви цифри`)

func setOf(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

func (u ukUnit) form(n int64) string {
	switch {
	case n%100 >= 11 && n%100 <= 14:
		return u.many
	case n%10 == 1:
		return u.one
	case n%10 >= 2 && n%10 <= 4:
		return u.few
	}
	return u.many
}

// after is the unit behind a number in a given case.
func (u ukUnit) after(n int64, c ukCase) string {
	form := u.form(n)
	if c == gen && form == u.one {
		return u.part
	}
	if c == gen {
		return u.many
	}
	if c == acc && form == u.one && u.gender == fem {
		return map[string]string{"тисяча": "тисячу", "година": "годину", "хвилина": "хвилину", "секунда": "секунду", "гривня": "гривню", "тонна": "тонну"}[u.one]
	}
	return form
}

// ukCardinal says a number in the gender of the counted word.
func ukCardinal(n int64, g ukGender, c ukCase) string {
	if n == 0 {
		return map[bool]string{true: ukOnesGen[0], false: ukOnes[0]}[c == gen]
	}
	var out []string
	for _, s := range ukScales {
		if k := n / s.size; k > 0 {
			if k > 1 {
				out = append(out, ukCardinal(k, s.unit.gender, c))
			}
			out = append(out, s.unit.after(k, c))
			n %= s.size
		}
	}
	hundreds, tens, ones := ukHundreds, ukTens, ukOnes
	if c == gen {
		hundreds, tens, ones = ukHundredsGen, ukTensGen, ukOnesGen
	}
	if n >= 100 {
		out = append(out, hundreds[n/100])
		n %= 100
	}
	if n >= 20 {
		out = append(out, tens[n/10])
		n %= 10
	}
	if n > 0 {
		out = append(out, ukOne(ones[n], n, g, c))
	}
	return strings.Join(out, " ")
}

func ukOne(usual string, n int64, g ukGender, c ukCase) string {
	switch {
	case n == 1 && g == fem:
		return map[ukCase]string{nom: "одна", gen: "однієї", acc: "одну", loc: "одній"}[c]
	case n == 1 && g == neut && c != gen:
		return "одне"
	case n == 2 && g == fem && c != gen:
		return "дві"
	}
	return usual
}

// ukOrdinal says a number as an adjective. Only its last part changes.
func ukOrdinal(n int64, end string) string {
	var head []string
	stem := ""
	switch {
	case n%1000 == 0 && n >= 1000 && n < 1e6:
		if k := n / 1000; k > 1 {
			stem = strings.ReplaceAll(ukCardinal(k, masc, gen), " ", "")
		}
		stem += "тисячн"
	case n%100 == 0 && n > 0:
		head, stem = ukHead(n-n%1000), ukOrdHundreds[n%1000/100]
	case n%100 < 20:
		head, stem = ukHead(n-n%100), ukOrdOnes[n%100]
	case n%10 == 0:
		head, stem = ukHead(n-n%100), ukOrdTens[n%100/10]
	default:
		head, stem = ukHead(n-n%10), ukOrdOnes[n%10]
	}
	if stem == "трет" {
		end = map[string]string{"ий": "ій", "а": "я", "е": "є", "ого": "ього", "ому": "ьому", "им": "ім", "ої": "ьої", "ій": "ій", "у": "ю", "их": "іх", "і": "і"}[end]
	}
	return strings.Join(append(head, stem+end), " ")
}

func ukHead(n int64) []string {
	if n == 0 {
		return nil
	}
	return []string{ukCardinal(n, masc, nom)}
}
