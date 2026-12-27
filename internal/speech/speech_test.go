package speech

import (
	"strings"
	"testing"
)

// The screen keeps the short form, the voice gets words in the right case.
func TestPlanSaysNumbersInWords(t *testing.T) {
	for _, c := range []struct{ lang, text, want string }{
		{"uk-UA", "Автобус №7 їде о 09:00", "Автобус номер сім їде о дев'ятій"},
		{"uk-UA", "Рух закрито з 09:00 до 12:00.", "Рух закрито з дев'ятої до дванадцятої."},
		{"uk-UA", "Години 09:00–12:00 змінили", "Години з дев'ятої до дванадцятої змінили"},
		{"uk-UA", "О 18:30, а не о 8:05", "О вісімнадцятій тридцять, а не о восьмій нуль п'ять"},
		{"uk-UA", "У 2024 році міст зник", "У дві тисячі двадцять четвертому році міст зник"},
		{"uk-UA", "24 серпня 1991 року", "двадцять четвертого серпня тисяча дев'ятсот дев'яносто першого року"},
		{"uk-UA", "Це 24.08.1991.", "Це двадцять четвертого серпня тисяча дев'ятсот дев'яносто першого року."},
		{"uk-UA", "до 2030 р. збудують", "до дві тисячі тридцятого року збудують"},
		{"uk-UA", "У 2023 вийшла гра", "У дві тисячі двадцять третьому році вийшла гра"},
		{"uk-UA", "Пробіг 5 км за 21 хв", "Пробіг п'ять кілометрів за двадцять одну хвилину"},
		{"uk-UA", "2 год і 1 хв", "дві години і одна хвилина"},
		{"uk-UA", "швидкість 120 км/год.", "швидкість сто двадцять кілометрів на годину."},
		{"uk-UA", "15% людей, 3,5% машин", "п'ятнадцять відсотків людей, три цілих п'ять десятих відсотка машин"},
		{"uk-UA", "близько 500 людей", "близько п'ятисот людей"},
		{"uk-UA", "10 000 кроків", "десять тисяч кроків"},
		{"uk-UA", "коштує $5 млн", "коштує п'ять мільйонів доларів"},
		{"uk-UA", "2 машини і 21 книга", "дві машини і двадцять одна книга"},
		{"uk-UA", "7-й раунд, 90-х років", "сьомий раунд, дев'яностих років"},
		{"uk-UA", "у XX столітті, на початку XIX ст.", "у двадцятому столітті, на початку дев'ятнадцятого століття."},
		{"uk-UA", "риба, жаби і т. д.", "риба, жаби і так далі."},
		{"uk-UA", "за -5°C", "за мінус п'ять градусів Цельсія"},
		{"uk-UA", "лише 15 % і № 7 в м. Ліхтар", "лише п'ятнадцять відсотків і номер сім в місті Ліхтар"},
		{"en-US", "It runs from 09:00 to 12:30", "It runs from nine o'clock to twelve thirty"},
		{"en-US", "In 2024, 2,500 people came", "In twenty twenty-four, two thousand five hundred people came"},
		{"en-US", "On August 24, 1991 it began", "On August twenty-fourth, nineteen ninety-one it began"},
		{"en-GB", "on 24 August 2005", "on the twenty-fourth of August two thousand five"},
		{"en-US", "The 1990s gave 3.5% more", "The nineteen nineties gave three point five percent more"},
		{"en-US", "It cost $5 million vs. €1", "It cost five million dollars versus one euro"},
		{"en-US", "The 21st try at 120 km/h", "The twenty-first try at one hundred twenty kilometers per hour"},
		{"de-DE", "Am 24. August 1991 um 18:30 Uhr", "Am vierundzwanzigsten August neunzehnhunderteinundneunzig um achtzehn Uhr dreißig"},
		{"de-DE", "z. B. 1 Kilometer oder 1.250 m", "zum Beispiel ein Kilometer oder eintausendzweihundertfünfzig Meter"},
		{"de-DE", "Von 09:00 bis 12:00", "Von neun Uhr bis zwölf Uhr"},
		{"de-DE", "2,5 Millionen € in 2024", "zwei Komma fünf Millionen Euro in zweitausendvierundzwanzig"},
		{"fr-FR", "En 2024, 5 km", "En 2024, 5 km"}, // the engine reads the digits by itself
	} {
		tokens := Plan(c.text, c.lang, nil)
		if got := Say(tokens); got != c.want {
			t.Errorf("%s %q\n got %q\nwant %q", c.lang, c.text, got, c.want)
		}
		var screen []string
		for _, tok := range tokens {
			screen = append(screen, tok.Screen)
			if Bare(tok.Say) == "" {
				t.Errorf("%q: %q is silent", c.text, tok.Screen)
			}
		}
		if got := strings.Join(screen, " "); got != c.text {
			t.Errorf("the screen lost words: %q != %q", got, c.text)
		}
	}
}

func TestDictionary(t *testing.T) {
	dict, err := CheckDict([]Entry{{" Nvidia ", "Енвідія"}, {"GTA 6", "джі-ті-ей шість"}, {"Rockstar Games", "Рокстар"}})
	if err != nil {
		t.Fatal(err)
	}
	tokens := Plan("«Nvidia» чекає GTA 6 від Rockstar Games.", "uk", dict)
	if got := Say(tokens); got != "«Енвідія» чекає джі-ті-ей шість від Рокстар." {
		t.Fatal(got)
	}
	if last := tokens[len(tokens)-1]; last.Screen != "Rockstar Games." || !tokens[0].Changed() || tokens[1].Changed() {
		t.Fatalf("%+v", tokens)
	}
	for _, bad := range [][]Entry{{{"", "а"}}, {{"а", "!"}}, {{"а", "б"}, {"А", "в"}}, {{"<b>", "б"}}, make([]Entry, MaxEntries+1)} {
		if _, err := CheckDict(bad); err == nil {
			t.Errorf("accepted %v", bad[0])
		}
	}
}

func heardOf(text string) []Heard {
	var out []Heard
	for i, w := range strings.Fields(text) {
		out = append(out, Heard{Word: w, Prob: .9, At: int64(i) * 300})
	}
	return out
}

// A control transcription may write numbers its own way. A wrong hour or name has to be heard by a person.
func TestCompareFindsWrongNumbersAndNames(t *testing.T) {
	text := "Автобус №7 у місті Ліхтар не їздить з 09:00 до 12:00 через ремонт мосту у 2024 році."
	tokens := Plan(text, "uk", nil)
	for _, c := range []struct{ heard, want string }{
		{"Автобус номер 7 у місті Ліхтар не їздить з 9 до 12 через ремонт мосту у 2024 році", ""},
		{"автобус номер сім у місті ліхтар не їздить з дев'ятої до дванадцятої через ремонт мосту у дві тисячі двадцять четвертому році", ""},
		{"Автобус номер 7 у місті Ліхтар не їздить з 8 до 12 через ремонт мосту у 2024 році", "09:00"},
		{"Автобус номер 7 у місті Лихвар-Град не їздить з 9 до 12 через ремонт мосту у 2024 році", "Ліхтар"},
		{"Автобус номер 7 у місті Ліхтар не їздить з 9 до 12", "2024"},
	} {
		r := Compare(tokens, heardOf(c.heard), "uk", nil)
		var list []string
		for _, d := range r.Doubts {
			list = append(list, d.Want)
		}
		if got := strings.Join(list, ","); c.want == "" && !r.Clear() || !strings.Contains(got, c.want) {
			t.Errorf("%q: %q %+v", c.heard, got, r)
		}
	}
	low := heardOf(text)
	low[1].Prob = .2
	if r := Compare(tokens, low, "uk", nil); len(r.Doubts) != 1 || r.Doubts[0].Kind != Number {
		t.Errorf("an unsure number passed: %+v", r)
	}
	if r := Compare(tokens, nil, "uk", nil); r.Clear() {
		t.Error("silence passed")
	}
}
