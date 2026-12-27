// Package rights decides whether a piece of footage may be edited into a commercial video. It knows the
// published terms of the libraries the farm searches and nothing about storage. What it does not know is
// never a permission: a video that can be downloaded is not yet a video that can be used.
package rights

import (
	"errors"
	"slices"
	"strings"
)

// Kinds of permission. The first group follows from the terms of the page, the second one is confirmed by
// the owner of the farm for one brand.
const (
	CC0     = "cc0"
	Public  = "pd"
	CCBY    = "cc-by"
	CCBYSA  = "cc-by-sa"
	Pexels  = "pexels"
	Pixabay = "pixabay"

	Own      = "own"
	Contract = "contract"
	Press    = "press"
	License  = "license"
	Denied   = "denied"
)

// Grant is what the owner decided about one source for one brand.
type Grant struct {
	Kind        string   `json:"kind"`
	Proof       string   `json:"proof,omitempty"`     // a page, a letter or a contract number
	Platforms   []string `json:"platforms,omitempty"` // empty means everywhere
	Attribution bool     `json:"attribution,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

// Permit is the answer for one shot.
type Permit struct {
	Kind        string   `json:"kind"` // empty: nobody knows
	Title       string   `json:"title"`
	Allowed     bool     `json:"allowed"`
	Reason      string   `json:"reason,omitempty"` // why it is not allowed
	Derivatives bool     `json:"derivatives"`
	Attribution bool     `json:"attribution"`
	Platforms   []string `json:"platforms,omitempty"`
	Confirmed   bool     `json:"confirmed"` // by the owner, not by the page
}

var titles = map[string]string{
	CC0: "CC0", Public: "Суспільне надбання", CCBY: "CC BY", CCBYSA: "CC BY-SA", Pexels: "Pexels License", Pixabay: "Pixabay License",
	Own: "Власний матеріал", Contract: "Письмовий дозвіл", Press: "Пресматеріали", License: "Куплена ліцензія", Denied: "Дозвіл відкликано",
}

// Kinds lists what the owner may confirm, in the order of the form.
func Kinds() [][2]string {
	out := [][2]string{}
	for _, k := range []string{Own, Contract, Press, License} {
		out = append(out, [2]string{k, titles[k]})
	}
	return out
}

// Check refuses a confirmation that proves nothing. Only an own recording needs no document.
func (g Grant) Check(known []string) error {
	if !slices.Contains([]string{Own, Contract, Press, License, Denied}, g.Kind) {
		return errors.New("оберіть підставу використання")
	}
	if n := len([]rune(strings.TrimSpace(g.Proof))); g.Kind != Own && g.Kind != Denied && n < 5 {
		return errors.New("додайте доказ: сторінку з умовами, лист або номер договору")
	} else if n > 500 {
		return errors.New("опис доказу задовгий")
	}
	for _, p := range g.Platforms {
		if !slices.Contains(known, p) {
			return errors.New("невідома платформа")
		}
	}
	return nil
}

// Decide joins the terms of the page with the decision of the owner. The owner wins both ways.
func Decide(terms, source string, g *Grant) Permit {
	if g == nil {
		return fromTerms(terms, source)
	}
	p := Permit{Kind: g.Kind, Title: titles[g.Kind], Allowed: g.Kind != Denied, Derivatives: g.Kind != Denied, Attribution: g.Attribution, Platforms: g.Platforms, Confirmed: true}
	if !p.Allowed {
		p.Reason = "дозвіл відкликано"
	}
	return p
}

func fromTerms(terms, source string) Permit {
	t := strings.ToLower(strings.Join(strings.Fields(terms), " "))
	src := strings.ToLower(source)
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(s string) bool { return strings.Contains(t, s) })
	}
	allow := func(kind string, credit bool) Permit {
		return Permit{Kind: kind, Title: titles[kind], Allowed: true, Derivatives: true, Attribution: credit}
	}
	refuse := func(kind, title, why string) Permit { return Permit{Kind: kind, Title: title, Reason: why} }
	switch {
	case t == "":
		return refuse("", "Права невідомі", "джерело не назвало ліцензії")
	case has("pexels license") && strings.Contains(src, "pexels.com"):
		return allow(Pexels, false)
	case has("pixabay content license", "pixabay license") && strings.Contains(src, "pixabay.com"):
		return allow(Pixabay, false)
	}
	free := has("creative commons", "cc0", "cc by", "cc-by", "public domain", "publicdomain", "pd-")
	switch {
	case !free:
		return refuse("", "Права невідомі", "умови не дозволяють комерційний монтаж прямо")
	case !strings.Contains(src, "wikimedia.org"):
		// Anyone can call somebody else's video free. Only an archive that checks its files is believed.
		return refuse("", "Ліцензію не перевірено", "ліцензію назвав той, хто завантажив файл")
	case has("-nc", " nc", "noncommercial", "non-commercial"):
		return refuse("cc-nc", "CC без комерції", "ліцензія забороняє комерційне використання")
	case has("-nd", " nd", "noderiv", "no deriv"):
		return refuse("cc-nd", "CC без змін", "ліцензія забороняє монтаж")
	case has("by-sa", "sharealike", "share alike"):
		p := refuse(CCBYSA, titles[CCBYSA], "увесь ролик довелося б віддати під тією самою ліцензією")
		p.Derivatives, p.Attribution = true, true
		return p
	case has("cc0", "publicdomain/zero"):
		return allow(CC0, false)
	case has("public domain", "publicdomain", "pd-"):
		return allow(Public, false)
	case has("cc by", "cc-by", "licenses/by/", "creative commons attribution"):
		return allow(CCBY, true)
	}
	return refuse("", "Права невідомі", "ліцензію не розпізнано")
}

// Covers explains which platform a permission does not reach. An empty answer means all of them are fine.
func (p Permit) Covers(platforms ...string) string {
	if !p.Allowed {
		return p.Reason
	}
	for _, name := range platforms {
		if len(p.Platforms) > 0 && !slices.Contains(p.Platforms, name) {
			return "дозвіл діє лише на " + strings.Join(p.Platforms, ", ")
		}
	}
	return ""
}

// Credit is the line a licence asks to publish next to the video.
func (p Permit) Credit(author, title string) string {
	if !p.Attribution {
		return ""
	}
	parts := []string{}
	for _, s := range []string{author, title} {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return ""
	}
	if !p.Confirmed {
		parts = append(parts, p.Title)
	}
	return strings.Join(parts, ", ")
}
