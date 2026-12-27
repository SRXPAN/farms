package research

import (
	"slices"
	"testing"
)

func TestUnprovenNumbers(t *testing.T) {
	facts := []string{"Автобус №7 змінить маршрут 12.05.2026 з 09:00 до 12:00 через ремонт мосту.", "The bridge is 700 m long and 1,000 people cross it."}
	for line, want := range map[string][]string{
		"Маршрут №7 зміниться з 09:00 до 12:00":       nil,
		"The bus changes its route from 9 am to noon": nil,
		"Ремонт коштує 700 тисяч гривень":             {"700k"},
		"Зміна почнеться о 08:00":                     {"08:00"},
		"700 meters, 1000 people":                     nil,
		"The bridge is 700 km long":                   {"700km"},
		"Зміна триває у 2026 році":                    nil,
		"Жодних чисел":                                nil,
	} {
		if got := Unproven(line, facts); !slices.Equal(got, want) {
			t.Errorf("%s: %v, expected %v", line, got, want)
		}
	}
}

func TestCauseIsNotAPassage(t *testing.T) {
	for line, want := range map[string]bool{
		"Чи встигнеш ти на переїзд через міст?":       false,
		"Через годину маршрут повернеться":            false,
		"Маршрут зміниться через ремонт мосту":        true,
		"Затори зросли, бо водії не читають новини":   true,
		"The route changes because of bridge repairs": true,
		"The bus crosses the bridge":                  false,
		"Любов до мосту":                              false,
	} {
		if got := Cause(line) != ""; got != want {
			t.Errorf("%s: %v (%q)", line, got, Cause(line))
		}
	}
	if n, size := Overlap("період зміни маршруту", "Маршрут змінено з 09:00"); n != 2 && n != 1 || size != 3 {
		t.Fatal(n, size)
	}
}
