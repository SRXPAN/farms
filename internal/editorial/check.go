package editorial

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"farms/internal/research"
)

// The levels of a problem. A blocking one stops even the author, a serious one stops the automation.
const (
	Block   = "block"
	Serious = "must"
	Remark  = "note"
)

// Whole parts of a script a problem may point at. Anything else is the ID of a scene.
const (
	OfHook    = "hook"
	OfCaption = "caption"
	OfTitle   = "title"
	OfStory   = "story"
)

// Problem tells what is wrong, where, why and what to do about it.
type Problem struct {
	Code  string `json:"code"`
	Scene string `json:"scene"`
	Why   string `json:"why"`
	Fix   string `json:"fix"`
	Level string `json:"level"`
	By    string `json:"by,omitempty"` // critic, empty for the rules
}

// The stances of a scene: what the viewer should take the line for.
const (
	Fact       = "fact"
	Question   = "question"
	Opinion    = "opinion"
	Metaphor   = "metaphor"
	Hypothesis = "hypothesis"
	Fiction    = "fiction"
)

// Stances lists every accepted stance.
var Stances = []string{Fact, Question, Opinion, Metaphor, Hypothesis, Fiction}

// Scene is one step of the text. It has no footage.
type Scene struct {
	ID, Role, Text, Stance string
	Facts                  []string
}

// Script is the text an editor judges.
type Script struct {
	Title, Promise, Answer, Hook, Caption string
	Scenes                                []Scene
}

// Rules are the conditions of one order.
type Rules struct {
	Genre   Genre
	Report  *research.Report // nil without research
	Given   []string         // the topic and the brief: the author's own words and numbers
	Sells   bool             // the video carries a call to action
	Cliches []string
}

var (
	supposed = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:якби|якщо|уявімо|уяви|уявіть|припустімо|припустимо|if|imagine|suppose|what if|gdyby|wyobraź|wenn|stell dir|si|imagina|imaginez|imagine)(?:[^\p{L}]|$)`)
	delay    = regexp.MustCompile(`(?i)(?:і |але |and |but )?(?:це ще не все|далі буде цікавіше|дивись до кінця|дивіться до кінця|залишайся з нами|зараз розповім|зараз дізнаєшся|а тепер найцікавіше|that['’]s not all|wait for it|stay tuned|watch (?:till|until|to) the end|keep watching|here['’]s where it gets|you won['’]t believe)`)
	// «В описі версії» is a source and not a call, so the description counts only when it sends the viewer there.
	calls = map[string]*regexp.Regexp{
		"link":      regexp.MustCompile(`(?i)link in|\bbio\b|посиланн|в шапці|у профілі|profile link|(?:шука|шукай|дивись|дивіться|знайд|детал|подробиц|більше|решта)\p{L}*[^.!?]{0,30} в описі|в описі\s*(?:[.!?]|$|під|профіл|відео|каналу|ролика|знайд|шука|дивись)`),
		"subscribe": regexp.MustCompile(`(?i)\bsubscribe\b|\bfollow (?:us|me|for)\b|підпиш|підписуй`),
		"comment":   regexp.MustCompile(`(?i)\bcomment (?:below|your)\b|напиш\p{L}* (?:в|у) комент|пиш\p{L}* (?:в|у) комент`),
	}
)

// Check is the free part of the editing: structure, evidence, repeats, promise and calls to action.
func Check(s Script, r Rules) []Problem {
	c := &checker{s: s, r: r}
	c.structure()
	c.evidence()
	c.substance()
	c.promise()
	c.calls()
	return c.out
}

type checker struct {
	s   Script
	r   Rules
	out []Problem
}

func (c *checker) add(level, code, scene, why, fix string) {
	c.out = append(c.out, Problem{Code: code, Scene: scene, Why: why, Fix: fix, Level: level})
}

func (c *checker) structure() {
	at, seen := 0, map[string]bool{}
	for _, sc := range c.s.Scenes {
		i := slices.IndexFunc(c.r.Genre.Roles, func(r Role) bool { return r.ID == sc.Role })
		if i < at {
			c.add(Serious, "structure", sc.ID, "Крок «"+orRole(c.r.Genre, sc.Role)+"» стоїть не на своєму місці", "Поверни порядок жанру «"+c.r.Genre.Title+"»")
			continue
		}
		at, seen[sc.Role] = i, true
	}
	for _, r := range c.r.Genre.Roles {
		if !seen[r.ID] {
			c.add(Serious, "structure", OfStory, "Немає кроку «"+r.Title+"»", "Додай сцену з цим кроком")
		}
	}
}

func orRole(g Genre, id string) string {
	if t := g.RoleTitle(id); t != "" {
		return t
	}
	return id
}

// Known returns the texts a number of the script may come from.
func (r Rules) Known() []string {
	known := slices.Clone(r.Given)
	if r.Report == nil {
		return known
	}
	for _, f := range r.Report.Usable() {
		known = append(known, f.Text, f.EventDate)
		for _, p := range f.Proofs {
			for _, src := range r.Report.Sources {
				if src.ID == p.Source {
					known = append(known, src.Published[:min(10, len(src.Published))])
				}
			}
		}
	}
	return known
}

// Numbers finds the numbers of a line nothing confirms. Without research nobody can check them, so it is
// only a remark for the author.
func (r Rules) Numbers(scene, line string) []Problem {
	missing := research.Unproven(line, r.Known())
	if len(missing) == 0 || r.Report != nil && r.Report.Kind == "fiction" {
		return nil
	}
	p := Problem{Code: "number", Scene: scene, Why: "Немає в доказах: " + strings.Join(missing, ", "), Fix: "Прибери це число або додай джерело, яке його підтверджує", Level: Block}
	if r.Report == nil {
		p.Level, p.Why = Remark, "Ні з чим звірити: "+strings.Join(missing, ", ")
	}
	return []Problem{p}
}

func (c *checker) evidence() {
	ranks := ""
	if c.r.Genre.ID == "top" || c.r.Genre.ID == "facts" { // the places of a list are not data
		for i := range len(c.s.Scenes) {
			ranks += fmt.Sprintf(" %d", i+1)
		}
	}
	rules := c.r
	rules.Given = append(slices.Clone(c.r.Given), ranks)
	for _, part := range [][2]string{{OfTitle, c.s.Title}, {OfHook, c.s.Hook}, {OfCaption, c.s.Caption}} {
		c.out = append(c.out, rules.Numbers(part[0], part[1])...)
	}
	facts := map[string]string{}
	checked := c.r.Report != nil && c.r.Report.Kind != "fiction"
	if checked {
		for _, f := range c.r.Report.Usable() {
			facts[f.ID] = f.Text
		}
	}
	for _, sc := range c.s.Scenes {
		c.out = append(c.out, rules.Numbers(sc.ID, sc.Text)...)
		if sc.Role == "assumption" && !supposed.MatchString(sc.Text) {
			c.add(Serious, "assumption", sc.ID, "Припущення звучить як факт", "Почни з «якби» чи «уявімо»")
		}
		if sc.Stance == Fiction && (c.r.Report == nil || c.r.Report.Kind != "fiction") && (len(c.s.Scenes) == 0 || !research.SaysFiction(c.s.Scenes[0].Text) || !research.SaysFiction(c.s.Caption)) {
			c.add(Block, "fiction", sc.ID, "Вигадку не позначено", "Назви історію вигаданою в першій сцені та в підписі")
		}
		if !checked || sc.Stance != Fact {
			continue
		}
		var linked []string
		for _, id := range sc.Facts {
			if text := facts[id]; text != "" {
				linked = append(linked, text)
			}
		}
		if len(linked) == 0 {
			c.add(Serious, "no_fact", sc.ID, "Твердження не спирається на жоден доказ", "Прив’яжи факт або скажи це як думку чи припущення")
			continue
		}
		if why := unprovenCause(sc.Text, linked); why != "" {
			c.add(Serious, "cause", sc.ID, why, "Розкажи події окремо, без «через» і «тому що», або знайди джерело причини")
		}
	}
}

// unprovenCause compares the named cause with the linked facts. Texts in two languages share no words,
// so there only the presence of any cause in the facts is checked.
func unprovenCause(line string, facts []string) string {
	cause := research.Cause(line)
	if cause == "" {
		return ""
	}
	named := false
	for _, f := range facts {
		proven := research.Cause(f)
		if proven == "" {
			continue
		}
		named = true
		common, _ := research.Overlap(line, f)
		if match, _ := research.Overlap(cause, f); match > 0 || common < 2 {
			return ""
		}
	}
	if named {
		return "Джерело називає іншу причину"
	}
	return "Джерело не називає причини"
}

func (c *checker) substance() {
	worn := map[string][]string{}
	total := 0
	for _, sc := range c.s.Scenes {
		for _, p := range c.r.Cliches {
			if strings.Contains(Spaced(sc.Text), p) {
				worn[sc.ID] = append(worn[sc.ID], strings.TrimSpace(p))
				total++
			}
		}
	}
	before := ""
	for i, sc := range c.s.Scenes {
		last := i == len(c.s.Scenes)-1
		shared, size := research.Overlap(sc.Text, before)
		switch {
		case size < 2:
			c.add(Serious, "empty_scene", sc.ID, "Сцена нічого не повідомляє", "Додай одну конкретну деталь: хто, де, що саме")
		case delay.MatchString(sc.Text):
			c.add(Serious, "filler", sc.ID, "Фраза лише обіцяє продовження", "Скажи саму думку замість обіцянки")
		case total > 1 && len(worn[sc.ID]) > 0:
			c.add(Serious, "filler", sc.ID, "Шаблонні слова без змісту: "+strings.Join(worn[sc.ID], ", "), "Назви, що саме видно, хто, де або скільки")
		case i > 0 && !last && shared == size:
			c.add(Serious, "empty_scene", sc.ID, "Сцена не додає нічого до попередніх", "Додай новий факт чи дію або прибери сцену")
		default:
			for _, old := range c.s.Scenes[:i] {
				if repeats(old.Text, sc.Text, last && old.ID == c.s.Scenes[0].ID) {
					c.add(Serious, "repeat", sc.ID, "Повторює думку сцени "+strings.TrimPrefix(old.ID, "s"), "Просунь думку далі: наслідок, причина або нова деталь")
					break
				}
			}
		}
		before += " " + sc.Text
	}
}

// The end may echo the hook, but not copy it.
func repeats(a, b string, echo bool) bool {
	shared, size := research.Overlap(a, b)
	if n, m := research.Overlap(b, a); m < size {
		shared, size = n, m
	}
	return size >= 3 && (shared == size || !echo && size >= 4 && shared*10 >= size*8)
}

func (c *checker) promise() {
	if len(c.s.Scenes) == 0 {
		return
	}
	last := c.s.Scenes[len(c.s.Scenes)-1]
	all := c.s.Title
	for _, sc := range c.s.Scenes {
		all += " " + sc.Text
	}
	if n := len(strings.Fields(c.s.Hook)); n > 14 {
		c.add(Serious, "hook", OfHook, fmt.Sprintf("Напис на %d слів не встигнуть прочитати", n), "Лиши 5–9 слів")
	} else if shared, size := research.Overlap(c.s.Hook, c.s.Promise+" "+all+" "+strings.Join(c.r.Given, " ")); size > 0 && shared == 0 {
		c.add(Serious, "hook", OfHook, "Напис не пов’язаний з історією", "Назви предмет історії")
	}
	if strings.HasSuffix(strings.TrimSpace(last.Text), "?") && !strings.ContainsAny(strings.TrimSuffix(strings.TrimSpace(last.Text), "?"), ".!…") {
		c.add(Serious, "no_answer", last.ID, "Історія закінчується питанням замість відповіді", "Дай відповідь на питання хука")
	} else if shared, size := research.Overlap(c.s.Answer, last.Text); size > 0 && shared*2 < size {
		c.add(Serious, "no_answer", last.ID, "Фінал не дає обіцяної відповіді: "+c.s.Answer, "Скажи цю відповідь прямо")
	}
	if shared, size := research.Overlap(c.s.Caption, all); size == 0 || shared == 0 {
		c.add(Serious, "caption", OfCaption, "Підпис не каже, про що відео", "Назви предмет і користь для глядача")
	}
}

// calls finds a call to action where none is allowed and two calls that compete.
func (c *checker) calls() {
	for i, sc := range c.s.Scenes {
		var kinds []string
		for kind, re := range calls {
			if re.MatchString(sc.Text) {
				kinds = append(kinds, kind)
			}
		}
		switch {
		case len(kinds) == 0:
		case slices.Contains(kinds, "link") && !c.r.Sells && c.r.Genre.ID != Own:
			c.add(Block, "cta", sc.ID, "Це відео без заклику, а сцена веде за посиланням", "Прибери заклик")
		case i < len(c.s.Scenes)-1:
			c.add(Serious, "cta", sc.ID, "Заклик звучить раніше за відповідь", "Перенеси заклик у фінал після відповіді")
		case len(kinds) > 1:
			c.add(Serious, "cta", sc.ID, "Два різні заклики в одній сцені", "Лиши один заклик")
		}
	}
}

// Spaced lowers a text to words between single spaces, so a phrase matches whole words only.
func Spaced(text string) string {
	words := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(text, "’", "'")), func(r rune) bool {
		return !isWord(r)
	})
	return " " + strings.Join(words, " ") + " "
}
