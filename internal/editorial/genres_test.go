package editorial

import (
	"slices"
	"strconv"
	"testing"

	"farms/internal/monetize"
	"farms/internal/research"
)

func report(kind string, texts ...string) *research.Report {
	r := &research.Report{Kind: kind, Ready: true}
	for i, t := range texts {
		r.Claims = append(r.Claims, research.Claim{ID: "F" + strconv.Itoa(i+1), Text: t, Status: research.Supported})
	}
	return r
}

type line struct {
	role, stance, text string
	facts              []string
}

func story(s Script, lines ...line) Script {
	for i, l := range lines {
		s.Scenes = append(s.Scenes, Scene{ID: "s" + strconv.Itoa(i+1), Role: l.role, Text: l.text, Stance: l.stance, Facts: l.facts})
	}
	return s
}

func f(ids ...string) []string { return ids }

type sample struct {
	genre  string
	report *research.Report
	given  []string
	script Script
}

var busFacts = report("news",
	"24 травня 2026 року автобус №7 у місті Ліхтар змінить маршрут з 09:00 до 12:00 через ремонт мосту.",
	"Міська рада Ліхтаря повідомила про зміну маршруту автобуса №7 22 травня 2026 року.",
	"Автобус №7 тимчасово їхатиме Садовою вулицею.",
	"Вартість ремонту мосту міська рада не назвала.")

// samples hold one honest story of every genre, in Ukrainian and in English.
var samples = []sample{
	{"news", busFacts, nil, story(Script{Title: "Автобус №7 і міст", Promise: "Коли автобус №7 не їде через міст?", Answer: "З 09:00 до 12:00 автобус їде Садовою вулицею",
		Hook: "Їдеш через міст автобусом №7?", Caption: "Автобус №7 у Ліхтарі 24 травня змінює маршрут. Перевір час перед виходом."},
		line{"event", Question, "Збираєшся 24 травня їхати через міст автобусом №7?", nil},
		line{"source", Fact, "Міська рада Ліхтаря 22 травня попередила про зміну маршруту.", f("F2")},
		line{"context", Fact, "На мосту ремонт, і автобуси туди не пустять.", f("F1")},
		line{"effects", Fact, "Сімка тимчасово піде Садовою вулицею, тож зупинку шукай там.", f("F3")},
		line{"unknown", Fact, "Скільки коштує ремонт, рада поки не назвала.", f("F4")},
		line{"answer", Fact, "Отже, з 09:00 до 12:00 автобус №7 їде Садовою, а не через міст.", f("F1", "F3")})},
	{"facts", report("explain", "Восьминіг має три серця.", "Два серця женуть кров через зябра, третє через тіло.", "Під час плавання третє серце зупиняється."), nil,
		story(Script{Title: "Три серця восьминога", Promise: "Навіщо восьминогу три серця?", Answer: "Два серця женуть кров через зябра, третє через тіло",
			Hook: "Навіщо восьминогу три серця?", Caption: "Три серця восьминога і чому він не любить плавати."},
			line{"riddle", Question, "Навіщо восьминогу аж три серця?", nil},
			line{"fact", Fact, "Коли він пливе, одне з них зупиняється.", f("F3")},
			line{"why", Fact, "Два серця женуть кров через зябра, а третє обслуговує все тіло.", f("F2")})},
	{"story", report("fiction"), nil, story(Script{Title: "Останній ліхтарник", Promise: "Чи засвітить старий ліхтарник вежу без оливи?", Answer: "Ліхтарник засвітив вежу дзеркалом і місяцем",
		Hook: "Вежа згасла за годину до шторму", Caption: "Вигадана історія про ліхтарника, вежу і дзеркало."},
		line{"setup", Fiction, "Це вигадана історія: старий ліхтарник Марко стереже вежу над затокою.", nil},
		line{"conflict", Fiction, "За годину до шторму олива скінчилася, а рибалки ще в морі.", nil},
		line{"climax", Fiction, "Марко знімає зі стіни велике дзеркало й несе нагору.", nil},
		line{"resolution", Fiction, "Дзеркало піймало місяць, вежа засвітилася, і ліхтарник побачив перший човен.", nil})},
	{"fun", report("fiction"), nil, story(Script{Title: "Кіт проти будильника", Promise: "Хто прокинеться першим?", Answer: "Будильник тепер боїться кота", Hook: "Кіт найняв будильник", Caption: "Вигаданий ранок одного кота і будильника."},
		line{"situation", Fiction, "Уявімо вигаданий ранок: кіт ставить будильник на п’яту.", nil},
		line{"escalation", Fiction, "Наступного дня він вимагає від будильника звіт про сніданок.", nil},
		line{"escalation", Fiction, "За тиждень кіт пише йому догану за запізнення на хвилину.", nil},
		line{"joke", Fiction, "Тепер будильник здригається, коли прокидається кіт. Він боїться звільнення.", nil})},
	{"top", nil, []string{"Three calm districts of the game city"}, story(Script{Title: "Calmest districts", Promise: "Which district is the calmest place to drive?", Answer: "The harbor road is the calmest district to drive",
		Hook: "Which district is calm enough to drive?", Caption: "Three districts of the city ranked by how relaxed driving feels."},
		line{"criterion", Opinion, "I ranked these districts by one thing: how relaxed you feel behind the wheel.", nil},
		line{"item", Opinion, "Third is downtown: wide streets, but every corner hides a taxi.", nil},
		line{"item", Opinion, "Second are the hills, where bends are slow and the view does the talking.", nil},
		line{"best", Opinion, "First place goes to the harbor road, the calmest district to drive after sunset.", nil})},
	{"investigation", busFacts, nil, story(Script{Title: "Хто закрив міст", Promise: "Чому автобус №7 зник з мосту?", Answer: "Автобус №7 змінює маршрут через ремонт мосту",
		Hook: "Куди зник автобус №7?", Caption: "Перевіряємо, чому автобус №7 оминає міст."},
		line{"question", Question, "Чому автобус №7 раптом оминає міст?", nil},
		line{"evidence", Fact, "Міська рада Ліхтаря 22 травня письмово оголосила зміну маршруту.", f("F2")},
		line{"doubt", Fact, "Вартості робіт рада не назвала, тож повної картини немає.", f("F4")},
		line{"conclusion", Fact, "Доведено лише одне: автобус №7 змінює маршрут через ремонт мосту.", f("F1")})},
	{"whatif", report("hypothesis", "Місяць спричиняє більшу частину припливів.", "Місяць стабілізує нахил осі Землі."), nil,
		story(Script{Title: "Земля без Місяця", Promise: "Що зміниться без Місяця найдужче?", Answer: "Найдужче зміниться нахил Землі, а з ним пори року",
			Hook: "Що, якби Місяць зник?", Caption: "Уявний експеримент: припливи й пори року без Місяця."},
			line{"assumption", Hypothesis, "Якби Місяць зник сьогодні вночі, море відчуло б це першим.", nil},
			line{"effect", Fact, "Саме Місяць спричиняє більшу частину припливів.", f("F1")},
			line{"effect", Hypothesis, "Береги могли б майже забути про великі припливи.", nil},
			line{"surprise", Hypothesis, "Але найдужче, ймовірно, зміниться нахил Землі, а разом із ним пори року.", nil})},
	{"games", nil, []string{"Stealth driving in the game"}, story(Script{Title: "Quiet escape", Promise: "How do you lose a chase without speed?", Answer: "You lose a chase by breaking the line of sight and waiting",
		Hook: "Lose a chase without speed", Caption: "How line of sight decides a chase in the game."},
		line{"mechanic", Opinion, "A chase in this game follows your last seen position, not your car.", nil},
		line{"demo", Opinion, "Turn twice behind a building and watch the patrols circle an empty corner.", nil},
		line{"why", Opinion, "So you lose the chase by breaking the line of sight and simply waiting.", nil})},
	{"myths", report("explain", "Great Wall of China is not visible from the Moon.", "Astronauts in low orbit could not reliably see the Wall with the naked eye."), nil,
		story(Script{Title: "The Wall from space", Promise: "Can you see the Great Wall from the Moon?", Answer: "No, the Great Wall is not visible from the Moon",
			Hook: "Great Wall from the Moon?", Caption: "The myth about the Great Wall of China and the Moon, checked."},
			line{"claim", Question, "Is the Great Wall of China really visible from the Moon?", nil},
			line{"test", Fact, "Even astronauts in low orbit could not reliably spot it with the naked eye.", f("F2")},
			line{"verdict", Fact, "Verdict: a myth, the Great Wall is not visible from the Moon.", f("F1")})},
	{"science", report("explain", "Лід займає більший об’єм, ніж вода, з якої він утворився.", "Молекули води у льоді складаються в просторі решітки."), nil,
		story(Script{Title: "Чому лід плаває", Promise: "Чому лід не тоне у воді?", Answer: "Лід займає більший об’єм, тому легший за воду", Hook: "Чому лід не тоне?", Caption: "Лід, вода і решітка молекул за пів хвилини."},
			line{"phenomenon", Question, "Чому шматок льоду не тоне у склянці?", nil},
			line{"analogy", Metaphor, "Уяви натовп, який узявся за руки: місця треба більше, людей стільки ж.", nil},
			line{"mechanism", Fact, "Молекули води у льоді так само стають у просторі решітки.", f("F2")},
			line{"limits", Opinion, "Натовп утомиться й розійдеться, а решітка тримається, доки холодно.", nil},
			line{"answer", Fact, "Тож лід займає більший об’єм за ту саму воду, і вода його виштовхує.", f("F1")})},
	{"minidoc", busFacts, nil, story(Script{Title: "Один ранок мосту", Promise: "Як ремонт мосту змінив один ранок міста?", Answer: "На три години автобус №7 перейшов на Садову вулицю",
		Hook: "Ранок, коли міст замовк", Caption: "Короткий літопис ремонту мосту в Ліхтарі та автобуса №7."},
		line{"event", Fact, "24 травня 2026 року міст у Ліхтарі зустрів ранок без автобусів.", f("F1")},
		line{"causes", Fact, "Маршрут №7 змінили через ремонт мосту.", f("F1")},
		line{"course", Fact, "Ще 22 травня міська рада попередила пасажирів.", f("F2")},
		line{"effects", Fact, "До полудня автобус №7 перейшов на Садову вулицю, і місто дізналося новий шлях.", f("F1", "F3")})},
}

func TestEveryGenreHasAnHonestStory(t *testing.T) {
	covered := map[string]bool{}
	for _, s := range samples {
		g, ok := Find(s.genre)
		if !ok {
			t.Fatal(s.genre)
		}
		kind := ""
		if s.report != nil {
			kind = s.report.Kind
		}
		if err := g.Fits(kind); err != nil {
			t.Error(s.genre, err)
		}
		for _, p := range Check(s.script, Rules{Genre: g, Report: s.report, Given: s.given}) {
			t.Errorf("%s %s %s: %s", s.genre, p.Scene, p.Code, p.Why)
		}
		covered[s.genre] = true
	}
	if len(genres) != 11 || len(covered) != len(genres) {
		t.Fatalf("%d stories for %d genres", len(covered), len(genres))
	}
}

func TestGenresFollowTheEvidence(t *testing.T) {
	for _, c := range []struct{ genre, kind string }{{"news", ""}, {"news", "fiction"}, {"minidoc", ""}, {"science", "fiction"}, {"drama", "news"}} {
		if _, err := Allowed(c.genre, c.kind, ""); err == nil {
			t.Errorf("%s with %q evidence was accepted", c.genre, c.kind)
		}
	}
	for _, kind := range []string{"", "news", "explain", "hypothesis", "fiction"} {
		list, err := Allowed(Auto, kind, "top_list")
		if err != nil || len(list) == 0 || slices.ContainsFunc(list, func(g Genre) bool { return g.Fits(kind) != nil }) {
			t.Errorf("%q: %v %v", kind, list, err)
		}
	}
	if list, _ := Allowed(Auto, "", "top_list"); list[0].ID != "top" {
		t.Errorf("the tone of the brand is ignored: %s", list[0].ID)
	}
}

func TestLengthFollowsTheMaterial(t *testing.T) {
	g, _ := Find("facts")
	last := 0
	for _, facts := range []int{1, 2, 4, 6, 9} {
		l, id, err := Measure(ByContent, "uk-UA", 0, facts, g)
		p := monetize.PresetFor(id)
		if err != nil || l.Sec < last || float64(l.Sec) < p.MinVoiceSec || float64(l.Sec) > p.MaxVoiceSec || l.Words[0] >= l.Words[1] || l.Accept[0] > l.Words[0] || l.Accept[1] < l.Words[1] {
			t.Errorf("%d facts: %+v %s %v", facts, l, id, err)
		}
		last = l.Sec
	}
	slow, _, _ := Measure(ByContent, "uk-UA", -10, 4, g)
	fast, _, _ := Measure(ByContent, "en-US", 10, 4, g)
	if slow.Words[1] >= fast.Words[0] {
		t.Errorf("language and tempo are ignored: %v %v", slow.Words, fast.Words)
	}
	// A chosen length is never exchanged for another one in silence.
	if _, _, err := Measure(monetize.Rewards70, "uk", 0, 2, g); err == nil {
		t.Error("70 seconds from two facts")
	}
	fixed, id, err := Measure(monetize.Short40, "uk", 0, 2, g)
	if want := monetize.PresetFor(monetize.Short40); err != nil || id != monetize.Short40 || fixed.Words != [2]int{want.MinWords, want.MaxWords} || fixed.Accept != [2]int{want.AcceptMinWords, want.AcceptMaxWords} {
		t.Errorf("%+v %s %v", fixed, id, err)
	}
}
