package research

import (
	"farms/internal/feeds"
	"fmt"
	"slices"
	"strings"
	"time"
)

// The states of a claim. Only supported and attributed ones reach the writer.
const (
	Supported  = "supported"
	Attributed = "attributed"
	Uncertain  = "uncertain"
	Unverified = "unverified"
	Conflict   = "conflict"
	Superseded = "superseded"
)

// found is one sentence of one article before it is compared with the others.
type found struct {
	text  string
	proof Proof
	sig   signature
	src   *article
}

// article keeps the text only while the research runs. The report stores short quotes.
type article struct {
	Source
	lines     map[string]bool
	numbers   []string
	corrects  bool
	published time.Time
	dated     bool
}

func clean(s string) string {
	t := feeds.FactField(s)
	if instruction.MatchString(t) {
		return ""
	}
	return t
}

func matches(text string, roots []string) (n int) {
	low := norm(text)
	for _, root := range roots {
		if strings.Contains(low, root) {
			n++
		}
	}
	return n
}

// add reads the claims of one article. Never trust model-produced text, URLs or offsets: each claim is
// a contiguous sentence of the sanitized article. The digest and the byte range reproduce it.
func (r *Report) add(src Source, body string, keys []string) {
	a := &article{Source: src, lines: map[string]bool{}, corrects: correction.MatchString(body)}
	a.published, a.dated = date(src.Published)
	spans := sentences(body)
	for _, s := range spans {
		line := body[s[0]:s[1]]
		a.lines[same(line)] = true
		a.numbers = append(a.numbers, sign(line, a.published, a.dated).numbers...)
	}
	for i, old := range r.articles {
		if !old.reprint(a) {
			continue
		}
		r.warn("Пропущено передрук або повторну адресу")
		if !a.Primary || old.Primary {
			return
		}
		r.articles = slices.Delete(r.articles, i, i+1) // the original replaces its copy
		r.found = slices.DeleteFunc(r.found, func(f found) bool { return f.src == old })
		break
	}
	if matches(body, keys) < min(2, len(keys)) {
		r.warn("У матеріалі немає тверджень за темою")
		return
	}
	r.nextID++
	a.ID = "S" + fmt.Sprint(r.nextID)
	added := 0
	for _, s := range spans {
		if added >= 6 || len(r.found) >= 36 {
			break
		}
		text := body[s[0]:s[1]]
		if n := len([]rune(text)); n < 15 || n > 220 || instruction.MatchString(text) || matches(text, keys) == 0 {
			continue
		}
		f := found{text: text, src: a, sig: sign(text, a.published, a.dated),
			proof: Proof{Source: a.ID, Fragment: fmt.Sprintf("utf8:%d-%d", s[0], s[1]), Quote: text}}
		if verify(f.text, f.proof, body, s[0]) {
			r.found = append(r.found, f)
			added++
		}
	}
	if added == 0 {
		r.warn("У матеріалі немає тверджень за темою")
		return
	}
	r.articles = append(r.articles, a)
	r.resolve()
}

func verify(claim string, p Proof, body string, pos int) bool {
	return pos >= 0 && pos+len(p.Quote) <= len(body) && body[pos:pos+len(p.Quote)] == p.Quote && claim == p.Quote
}

// copied is the share of common sentences in the shorter article, in percent.
func (a *article) copied(b *article) int {
	if len(a.lines) > len(b.lines) {
		a, b = b, a
	}
	n := 0
	for line := range a.lines {
		if b.lines[line] {
			n++
		}
	}
	return n * 100 / max(1, len(a.lines))
}

// A copy with another number is not skipped: it may be the correction or a contradiction.
func (a *article) reprint(b *article) bool {
	return a.URL == b.URL || a.Digest == b.Digest ||
		a.copied(b) >= 80 && a.corrects == b.corrects && (subset(a.numbers, b.numbers) || subset(b.numbers, a.numbers))
}

func (a *article) independent(b *article) bool {
	return feeds.DifferentSites(a.Domain, b.Domain) && a.copied(b) < 50
}

// group is one fact with everything that was said about it.
type group struct {
	claim Claim
	items []found
}

func (g *group) from(src *article) bool {
	return slices.ContainsFunc(g.items, func(f found) bool { return f.src == src })
}

// resolve rebuilds the claims from all sentences, so the order of reading does not change the verdict.
func (r *Report) resolve() {
	var groups []*group
next:
	for _, f := range r.found {
		for _, g := range groups {
			for _, old := range g.items {
				if same(old.text) == same(f.text) || sameFact(old.sig, f.sig) && !statement.MatchString(old.text+f.text) &&
					uncertainty.MatchString(old.text) == uncertainty.MatchString(f.text) {
					g.items = append(g.items, f)
					continue next
				}
			}
		}
		groups = append(groups, &group{items: []found{f}})
	}
	for _, g := range groups {
		// The shorter wording is the common part of both sources.
		slices.SortStableFunc(g.items, func(a, b found) int { return len(a.sig.words) - len(b.sig.words) })
		first := g.items[0]
		g.claim = Claim{Text: first.text, EventDate: first.sig.event, Until: r.Until}
		for _, f := range g.items {
			g.claim.Proofs = append(g.claim.Proofs, f.proof)
		}
		g.claim.Status, g.claim.Reason = r.judge(g)
	}
	for _, a := range groups {
		for _, b := range groups {
			if a != b && a.corrects(b) {
				b.claim.Status, b.claim.Reason = Superseded, "Виправлено пізнішим повідомленням"
				if a.claim.Status == Supported {
					a.claim.Reason = "Підтверджено прямим виправленням попередніх даних"
				}
			}
		}
	}
	for i, a := range groups {
		for _, b := range groups[i+1:] {
			if len(a.items) == 0 || len(b.items) == 0 || a.claim.Status == Superseded || b.claim.Status == Superseded || !a.disputes(b) {
				continue
			}
			a.claim.Status, a.claim.Reason = Conflict, "Розбіжність у числах, даті або запереченні"
			a.claim.Proofs = append(a.claim.Proofs, b.claim.Proofs...)
			b.items = nil
		}
	}
	r.Claims, r.Sources = nil, nil
	for _, g := range groups {
		if len(g.items) > 0 {
			g.claim.ID = "F" + fmt.Sprint(len(r.Claims)+1)
			r.Claims = append(r.Claims, g.claim)
		}
	}
	for _, a := range r.articles {
		r.Sources = append(r.Sources, a.Source)
	}
}

func (r *Report) judge(g *group) (status, reason string) {
	first := g.items[0]
	primary := slices.ContainsFunc(g.items, func(f found) bool { return f.src.Primary })
	event, dated := date(first.sig.event)
	from, _ := date(r.From)
	switch {
	case uncertainty.MatchString(first.text):
		return Uncertain, "Чутка або непідтверджене повідомлення"
	case denial.MatchString(first.text):
		return Uncertain, "Спростування без підтвердженого факту"
	case first.sig.broken:
		return Uncertain, "Некоректна дата події"
	case r.Kind == "news" && slices.ContainsFunc(first.sig.numbers, func(n string) bool { return strings.HasPrefix(n, "--") }):
		return Uncertain, "Неповна дата події"
	case r.Kind == "news" && dated && event.Before(from.AddDate(0, 0, -1)):
		return Uncertain, "Подія поза обраним періодом"
	case statement.MatchString(first.text) && primary:
		return Attributed, "Лише заява з обов’язковим посиланням на автора"
	case statement.MatchString(first.text):
		return Unverified, "Заява потребує першоджерела"
	case primary:
		return Supported, "Пряме джерело з переліку власника"
	case r.Kind != "news":
		return Supported, "Дослівний фрагмент довідкового матеріалу"
	}
	for i, a := range g.items {
		for _, b := range g.items[i+1:] {
			if same(a.text) != same(b.text) && a.src.independent(b.src) {
				return Supported, "Збіг даних на двох незалежних сайтах"
			}
		}
	}
	return Unverified, "Потрібне незалежне підтвердження"
}

// corrects: a later article of the owner's primary source, or of the same publisher, names the
// correction. Every proof of the old value must be older.
func (g *group) corrects(old *group) bool {
	if g.claim.Status == Uncertain || g.claim.Status == Superseded {
		return false
	}
	return slices.ContainsFunc(g.items, func(f found) bool {
		if !f.src.corrects || !f.src.dated {
			return false
		}
		return !slices.ContainsFunc(old.items, func(o found) bool {
			direct := contradicts(f.sig, o.sig) || slices.ContainsFunc(f.sig.gone, func(n string) bool {
				return slices.Contains(o.sig.numbers, n) && !slices.Contains(f.sig.numbers, n)
			}) && within(f.sig.words, o.sig.words, false) >= 2
			return o.src == f.src || !o.src.dated || !f.src.published.After(o.src.published) || !direct ||
				!f.src.Primary && feeds.DifferentSites(f.src.Domain, o.src.Domain)
		})
	})
}

// disputes: a rumour alone does not shake a fact, a denial does. A source that supports both sentences
// speaks about two different things.
func (g *group) disputes(b *group) bool {
	rumour := func(x *group) bool {
		return uncertainty.MatchString(x.items[0].text) && !denial.MatchString(x.items[0].text)
	}
	if rumour(g) || rumour(b) {
		return false
	}
	for _, x := range g.items {
		for _, y := range b.items {
			if x.src != y.src && !g.from(y.src) && !b.from(x.src) && contradicts(x.sig, y.sig) {
				return true
			}
		}
	}
	return false
}

// Usable are the claims the writer may state. In news one open contradiction stops the whole report,
// in reference topics only the disputed claim is left out.
func (r Report) Usable() []Claim {
	var out []Claim
	for _, c := range r.Claims {
		if c.Status == Conflict && r.Kind == "news" {
			return nil
		}
		if c.Status == Supported || c.Status == Attributed {
			out = append(out, c)
		}
	}
	return out
}

// keepIDs gives the claims of a new report the IDs their texts had before. The sources come in any order, and a
// script that names F1 must not find another fact under it after a refresh.
func (r *Report) keepIDs(old Report) {
	known, last := map[string]string{}, 0
	for _, c := range old.Claims {
		known[same(c.Text)] = c.ID
		n := 0
		_, _ = fmt.Sscanf(c.ID, "F%d", &n)
		last = max(last, n)
	}
	if last == 0 {
		return
	}
	taken := map[string]bool{}
	for i := range r.Claims {
		id := known[same(r.Claims[i].Text)]
		if id == "" || taken[id] {
			last++
			id = fmt.Sprintf("F%d", last)
		}
		taken[id], r.Claims[i].ID = true, id
	}
}

// Confirms reports whether every fact the old report allowed still stands under the same or stricter rules.
func (r Report) Confirms(old Report) bool {
	if old.Kind == "news" && r.Kind != "news" {
		return false
	}
	now := map[string]Claim{}
	for _, c := range r.Usable() {
		now[same(c.Text)] = c
	}
	for _, c := range old.Usable() { // the script names its facts by ID, so the same text under another ID is no proof
		if n := now[same(c.Text)]; n.Status == "" || n.ID != c.ID || c.Status == Supported && n.Status != Supported {
			return false
		}
	}
	return true
}
