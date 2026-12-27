// Package research builds bounded, extractive evidence before a topic enters production.
package research

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"farms/internal/feeds"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

type Settings struct {
	Kind string   `json:"kind"`
	URLs []string `json:"urls"`
	Wiki bool     `json:"wiki"`
	Days int      `json:"days"`
}
type Request struct {
	Settings
	Brand, Topic, Query, Angle, Language, Country, Zone string
}
type Source struct {
	ID        string `json:"id"`
	URL       string `json:"source_url"`
	Domain    string `json:"domain"`
	Author    string `json:"author,omitempty"`
	Published string `json:"published_date,omitempty"`
	Retrieved string `json:"retrieved_at"`
	Digest    string `json:"sha256"`
	Primary   bool   `json:"primary"`
}
type Proof struct {
	Source   string `json:"source"`
	Fragment string `json:"fragment"`
	Quote    string `json:"quote"`
}
type Claim struct {
	ID        string  `json:"id"`
	Text      string  `json:"text"`
	Status    string  `json:"status"`
	Reason    string  `json:"reason"`
	EventDate string  `json:"event_date,omitempty"`
	Until     string  `json:"valid_until"`
	Proofs    []Proof `json:"proofs"`
}
type Report struct {
	Version  string   `json:"version"`
	Kind     string   `json:"kind"`
	AsOf     string   `json:"as_of"`
	From     string   `json:"from"`
	Until    string   `json:"valid_until"`
	Sources  []Source `json:"sources"`
	Claims   []Claim  `json:"claims"`
	Warnings []string `json:"warnings,omitempty"`
	Ready    bool     `json:"ready"`

	// Working state of one run, never stored.
	articles []*article
	found    []found
	nextID   int
}

func hash(x any) string {
	data, _ := json.Marshal(x)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}
func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

var (
	news = regexp.MustCompile(`(?i)\b(news|today|yesterday|breaking|announced|reportedly|latest|rumou?r)\b|новин|сьогодні|вчора|заявив|повідомил|чутк|анонсув|поді[яї]|новост|сегодня|wydarzeni|nachrichten|noticias`)
	// eventWords mark a real event only while the author has not chosen the kind.
	eventWords = regexp.MustCompile(`(?i)\b(closes|closed|closure|launch(?:es|ed)?|crash(?:es|ed)?|elections?|earthquake|recall(?:ed)?|strike|outage|cancel(?:s|led))\b|зміна маршрут|змін(?:ять|или|ено)|закри(?:ють|ли|то|ття)|відкри(?:ють|ли|то|ття)|запуст|скасу|аварі|пожеж|вибух|обстріл|землетрус|вибори`)
	reference  = regexp.MustCompile(`(?i)^(why|how|what|чому|як|що таке|навіщо|історія|history) `)
)

func (s Settings) Validate() error {
	if !slices.Contains([]string{"auto", "news", "explain", "hypothesis", "fiction"}, s.Kind) || len(s.URLs) > 6 || s.Days < 0 || s.Days > 3650 {
		return errors.New("перевірте формат, період та кількість джерел (до 6)")
	}
	for _, raw := range s.URLs {
		if _, err := feeds.ResearchURL(raw); err != nil {
			return err
		}
	}
	return nil
}
func (r *Request) normalize(now time.Time) error {
	if err := r.Validate(); err != nil {
		return err
	}
	_, event, _ := readDates(r.Query, now, true)
	day, dated := date(event)
	recent := dated && now.Sub(day).Abs() < 60*24*time.Hour
	r.Query, r.Angle = norm(r.Query), norm(r.Angle)
	r.Language = norm(r.Language)
	r.Country = strings.ToUpper(strings.TrimSpace(r.Country))
	if r.Query == "" || r.Brand == "" || r.Topic == "" {
		return errors.New("оберіть тему й бренд")
	}
	if news.MatchString(r.Query + " " + r.Angle) {
		r.Kind = "news"
	}
	if r.Kind == "auto" {
		r.Kind = "explain"
		if recent || eventWords.MatchString(r.Query) && !reference.MatchString(r.Query) {
			r.Kind = "news"
		}
		if strings.Contains(r.Query, "що було б") || strings.HasPrefix(r.Query, "what if ") {
			r.Kind = "hypothesis"
		}
	}
	if r.Days == 0 {
		r.Days = 3650
		if r.Kind == "news" {
			r.Days = 7
		}
	}
	if r.Kind == "news" {
		r.Days = min(r.Days, 30)
	}
	for i, raw := range r.URLs {
		u, _ := feeds.ResearchURL(raw)
		r.URLs[i] = u.String()
	}
	slices.Sort(r.URLs)
	r.URLs = slices.Compact(r.URLs)
	return nil
}

// roots cut the ending of a word, so «маршруту» also finds «маршрутом».
func roots(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		v := []rune(w)
		out[i] = string(v[:len(v)-min(2, max(0, len(v)-4))])
	}
	return out
}

func terms(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(norm(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
		if len([]rune(w)) < 3 || strings.Contains(" what how why the about and does are this that when where was who for що чому так про як для які було новини новина news today факти цікаві ", " "+w+" ") || slices.Contains(out, w) {
			continue
		}
		out = append(out, w)
	}
	return out[:min(12, len(out))]
}
func (r Request) interval(now time.Time) (time.Time, time.Time) {
	ttl := 24 * time.Hour
	if r.Kind == "news" {
		ttl = time.Hour
	}
	return now.AddDate(0, 0, -r.Days), now.Add(ttl)
}
func (r *Report) warn(msg string) {
	if len(r.Warnings) < 8 && !slices.Contains(r.Warnings, msg) {
		r.Warnings = append(r.Warnings, msg)
	}
}
