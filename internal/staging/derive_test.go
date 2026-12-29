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

func TestAThoughtOnACardIsFinished(t *testing.T) {
	for line, want := range map[string]string{
		"Довга пауза означає, що до грози ще кілька кілометрів, коротка кличе в дім.": "",
		"Чи зміняться ціни на квитки, музей у повідомленні поки не каже.":             "",
		"Коли ці функції будуть на планшетах, в описі поки не сказано.":               "",
		"Отже, річ не в ній, хоч і звучить дуже переконливо.":                         "Річ не в ній",
		"Якщо тертя зникне, усе ковзає. Навіть цвях у стіні не тримався б.":           "Навіть цвях у стіні не тримався б",
		"І дошка має бути міцною, інакше зламається саме вона.":                       "",
		"Насправді вони виникають одночасно, але світло швидше.":                      "Насправді вони виникають одночасно",
		"Дошка повертається навколо опори, бо так влаштований важіль.":                "Дошка повертається навколо опори",
		"The long pause means, that the storm is still far away.":                     "",
	} {
		got := ""
		if g := Thought(line, "", Evidence{Known: []string{line}}); g != nil {
			got = g.Text
		}
		if got != want {
			t.Errorf("%s: %q, want %q", line, got, want)
		}
	}
}
