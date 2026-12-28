package connect

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"farms/internal/config"
	"farms/internal/research"
)

// Found is one result of a trial search: where it comes from, whose it is and what its terms are.
type Found struct {
	Title   string  `json:"title"`
	Author  string  `json:"author,omitempty"`
	Page    string  `json:"page"`
	Licence string  `json:"licence"`
	Terms   string  `json:"terms,omitempty"` // the address of the licence
	Seconds float64 `json:"seconds,omitempty"`
}

// Search asks one source of media or facts the way the farm asks it. Nothing is downloaded.
func (p Prober) Search(ctx context.Context, c config.Config, module, query string) ([]Found, Result) {
	switch module {
	case "stocks:pexels":
		return p.pexels(ctx, c, query)
	case "stocks:pixabay":
		return p.pixabay(ctx, c, query)
	case "stocks:commons":
		return p.commons(ctx, c, query)
	case "research":
		return p.wikipedia(ctx, c, query)
	}
	return nil, Result{Kind: Setting, Detail: "Пробного пошуку тут немає"}
}

func (p Prober) sample(module string) func(context.Context, config.Config) Result {
	return func(ctx context.Context, c config.Config) Result {
		_, got := p.Search(ctx, c, module, "nature")
		return got
	}
}

func left(service string, header http.Header, period string) Result {
	r := Result{Kind: OK, Detail: service + " приймає ключ"}
	rest, err := strconv.Atoi(header.Get("X-RateLimit-Remaining"))
	limit, err2 := strconv.Atoi(header.Get("X-RateLimit-Limit"))
	if err == nil && err2 == nil && limit > 0 {
		r.Detail += ". Залишилося запитів " + period + ": " + strconv.Itoa(rest) + " з " + strconv.Itoa(limit)
	}
	return r
}

func (p Prober) pexels(ctx context.Context, c config.Config, query string) ([]Found, Result) {
	got, ok := p.ask(ctx, "GET", "https://api.pexels.com/v1/videos/search?"+url.Values{"query": {query}, "per_page": {"6"}}.Encode(), map[string]string{"Authorization": c.Value("PEXELS_API_KEY")}, nil)
	if !ok {
		return nil, offline("Pexels")
	}
	if got.status != 200 {
		return nil, byStatus("Pexels", got.status)
	}
	var list struct {
		Videos []struct {
			URL      string  `json:"url"`
			Duration float64 `json:"duration"`
			User     struct {
				Name string `json:"name"`
			} `json:"user"`
		} `json:"videos"`
	}
	_ = json.Unmarshal(got.body, &list)
	out := []Found{}
	for _, v := range list.Videos {
		out = append(out, Found{Title: titleOf(v.URL), Author: v.User.Name, Page: v.URL, Licence: "Pexels License", Terms: "https://www.pexels.com/license/", Seconds: v.Duration})
	}
	return public(out), left("Pexels", got.header, "цього місяця")
}

func (p Prober) pixabay(ctx context.Context, c config.Config, query string) ([]Found, Result) {
	got, ok := p.ask(ctx, "GET", "https://pixabay.com/api/videos/?"+url.Values{"key": {c.Value("PIXABAY_API_KEY")}, "q": {query}, "per_page": {"6"}, "safesearch": {"true"}}.Encode(), nil, nil)
	if !ok {
		return nil, offline("Pixabay")
	}
	if got.status == 400 {
		return nil, byStatus("Pixabay", 401)
	}
	if got.status != 200 {
		return nil, byStatus("Pixabay", got.status)
	}
	var list struct {
		Hits []struct {
			Page     string  `json:"pageURL"`
			Tags     string  `json:"tags"`
			User     string  `json:"user"`
			Duration float64 `json:"duration"`
		} `json:"hits"`
	}
	_ = json.Unmarshal(got.body, &list)
	out := []Found{}
	for _, v := range list.Hits {
		out = append(out, Found{Title: v.Tags, Author: v.User, Page: v.Page, Licence: "Pixabay Content License", Terms: "https://pixabay.com/service/license-summary/", Seconds: v.Duration})
	}
	return public(out), left("Pixabay", got.header, "цієї хвилини")
}

// titleOf reads the words of a page address: https://www.pexels.com/video/a-river-in-fog-1234/
func titleOf(page string) string {
	u, err := url.Parse(page)
	if err != nil {
		return "Відео"
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	words := slices.DeleteFunc(strings.Split(parts[len(parts)-1], "-"), func(w string) bool { _, err := strconv.Atoi(w); return w == "" || err == nil })
	if len(words) == 0 {
		return "Відео"
	}
	return strings.Join(words, " ")
}

// public keeps only pages a browser may open.
func public(list []Found) []Found {
	return slices.DeleteFunc(list, func(f Found) bool {
		u, err := url.Parse(f.Page)
		return err != nil || u.Scheme != "https" || u.Host == ""
	})
}

var (
	tags   = regexp.MustCompile(`<[^>]*>`)
	free   = regexp.MustCompile(`(?i)^(cc0|cc by( |-|$)|public domain|pd\b|no restrictions)`)
	closed = regexp.MustCompile(`(?i)\b(nc|nd)\b`)
)

func plain(value any) string {
	s, _ := value.(string)
	text := []rune(strings.Join(strings.Fields(html.UnescapeString(tags.ReplaceAllString(s, " "))), " "))
	return string(text[:min(len(text), 160)])
}

// wiki asks one site of Wikimedia. Its rules want a contact in the name of the client and no request while it is overloaded.
func (p Prober) wiki(ctx context.Context, c config.Config, host string, args url.Values) (reply, Result) {
	agent := research.SearchAgent(c.Value("RESEARCH_CONTACT"))
	header := map[string]string{}
	if agent != "" {
		header["User-Agent"] = agent
	}
	for k, v := range map[string]string{"action": "query", "format": "json", "formatversion": "2", "maxlag": "5"} {
		args.Set(k, v)
	}
	got, ok := p.ask(ctx, "GET", "https://"+host+"/w/api.php?"+args.Encode(), header, nil)
	switch {
	case !ok:
		return got, offline("Wikimedia")
	case got.status == 403 && agent == "":
		return got, Result{Kind: Setting, Detail: "Wikimedia не відповідає безіменним програмам. Впишіть свою пошту в підключенні «Дослідження тем»"}
	case got.status != 200:
		return got, byStatus("Wikimedia", got.status)
	}
	var fail struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(got.body, &fail) != nil {
		return got, Result{Kind: Network, Detail: "Wikimedia відповіла незрозуміло. Спробуйте пізніше"}
	}
	if fail.Error.Code != "" {
		return got, Result{Kind: Limit, Detail: "Wikimedia зараз перевантажена. Програма спробує пізніше"}
	}
	return got, Result{Kind: OK, Detail: "Wikimedia відповідає"}
}

type commonsPage struct {
	Index int    `json:"index"`
	Title string `json:"title"`
	Info  []struct {
		Page     string  `json:"descriptionurl"`
		Duration float64 `json:"duration"`
		Meta     map[string]struct {
			Value any `json:"value"`
		} `json:"extmetadata"`
	} `json:"videoinfo"`
}

func (p Prober) commons(ctx context.Context, c config.Config, query string) ([]Found, Result) {
	got, answer := p.wiki(ctx, c, "commons.wikimedia.org", url.Values{"generator": {"search"}, "gsrnamespace": {"6"}, "gsrlimit": {"12"}, "gsrsearch": {query + " filetype:video"},
		"prop": {"videoinfo"}, "viprop": {"url|size|extmetadata"}, "viextmetadatafilter": {"LicenseShortName|LicenseUrl|Artist|Restrictions"}, "viextmetadatalanguage": {"en"}})
	if !answer.Works() || answer.Kind == Limit {
		return nil, answer
	}
	var list struct {
		Query struct {
			Pages []commonsPage `json:"pages"`
		} `json:"query"`
	}
	_ = json.Unmarshal(got.body, &list)
	pages := list.Query.Pages
	slices.SortStableFunc(pages, func(a, b commonsPage) int { return a.Index - b.Index })
	out := []Found{}
	for _, page := range pages {
		if len(page.Info) != 1 {
			continue
		}
		info := page.Info[0]
		name := plain(info.Meta["LicenseShortName"].Value)
		if !free.MatchString(name) || closed.MatchString(strings.ReplaceAll(name, "-", " ")) || plain(info.Meta["Restrictions"].Value) != "" {
			continue // the farm does not take such files either
		}
		title := strings.TrimPrefix(page.Title, "File:")
		if at := strings.LastIndex(title, "."); at > 0 {
			title = title[:at]
		}
		terms := plain(info.Meta["LicenseUrl"].Value)
		if !strings.HasPrefix(terms, "https://") {
			terms = ""
		}
		out = append(out, Found{Title: title, Author: plain(info.Meta["Artist"].Value), Page: info.Page, Licence: name, Terms: terms, Seconds: info.Duration})
	}
	return public(out[:min(len(out), 6)]), answer
}

func (p Prober) wikipedia(ctx context.Context, c config.Config, query string) ([]Found, Result) {
	if research.SearchAgent(c.Value("RESEARCH_CONTACT")) == "" {
		return nil, Result{Kind: Setting, Detail: "Для пошуку впишіть свою пошту: Вікіпедія просить програми представлятися"}
	}
	got, answer := p.wiki(ctx, c, "uk.wikipedia.org", url.Values{"list": {"search"}, "srsearch": {query}, "srlimit": {"6"}, "srprop": {""}})
	if !answer.Works() || answer.Kind == Limit {
		return nil, answer
	}
	var list struct {
		Query struct {
			Search []struct {
				Title string `json:"title"`
			} `json:"search"`
		} `json:"query"`
	}
	_ = json.Unmarshal(got.body, &list)
	out := []Found{}
	for _, m := range list.Query.Search {
		out = append(out, Found{Title: m.Title, Author: "Автори Вікіпедії", Page: "https://uk.wikipedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(m.Title, " ", "_")),
			Licence: "CC BY-SA 4.0", Terms: "https://creativecommons.org/licenses/by-sa/4.0/deed.uk"})
	}
	return out, Result{Kind: OK, Detail: "Вікіпедія відповідає"}
}

// research opens the front page of every trusted site and, when there is a contact, asks Wikipedia.
func (p Prober) research(ctx context.Context, c config.Config) Result {
	var hosts []string
	for _, key := range []string{"RESEARCH_PRIMARY", "RESEARCH_NEWS", "RESEARCH_DOMAINS"} {
		list, bad := research.ParseHosts(c.Value(key))
		if len(bad) > 0 {
			return Result{Kind: Setting, Detail: "«" + bad[0] + "» не схоже на адресу сайту. Впишіть лише назву, наприклад museum.example.org"}
		}
		hosts = append(hosts, list...)
	}
	silent := make([]bool, len(hosts))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 6)
	for i, host := range hosts {
		wait.Add(1)
		go func() {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			got, ok := p.ask(ctx, "GET", "https://"+host+"/", nil, nil)
			silent[i] = !ok || got.status >= 500 || got.status == 404
		}()
	}
	wait.Wait()
	var down []string
	for i, host := range hosts {
		if silent[i] {
			down = append(down, host)
		}
	}
	if len(down) > 0 {
		return Result{Kind: Setting, Detail: "Не відповідає: " + strings.Join(down, ", ") + ". Перевірте назву сайту. Решта працює"}
	}
	if c.Value("RESEARCH_CONTACT") == "" {
		return Result{Kind: OK, Detail: "Сайти відповідають: " + strconv.Itoa(len(hosts)) + ". Без пошти програма бере лише посилання, які ви дасте до теми"}
	}
	if _, got := p.wikipedia(ctx, c, "наука"); got.Kind != OK {
		return got
	}
	return Result{Kind: OK, Detail: "Вікіпедія відповідає, довірених сайтів: " + strconv.Itoa(len(hosts))}
}
