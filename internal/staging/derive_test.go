package staging

import "testing"

// The card shows the number big and these words under it. The first two lines come from the pilot of R8: the card said
// «10:00 · … відвідувачів уже» and «1829 · року».
func TestNumberCardHasAWholeName(t *testing.T) {
	for line, want := range map[string]string{
		"За попереднім розкладом двері чекали відвідувачів уже о 10:00.": "За попереднім розкладом двері чекали відвідувачів",
		"На другій, від 1829 року, межа вже йде річкою.":                 "межа вже йде річкою",
		"Зміна діє з 09:00 до 12:00, про це написано у виправленні.":     "Зміна діє",
		"Першу карту Озерного краю склали 1801 року.":                    "Першу карту Озерного краю склали",
		"The museum opens only at 11:00.": "The museum opens",
		"Це був 1829 рік.":                "Це був",
		"1829 рік.":                       "рік",
	} {
		at := valued.FindStringIndex(line)
		if got := around(line, at[0], at[1]); got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}
