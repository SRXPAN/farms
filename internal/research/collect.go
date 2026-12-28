package research

import (
	"context"
	"crypto/sha256"
	"farms/internal/db"
	"farms/internal/feeds"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// collector reads the pages of one research within shared limits.
type collector struct {
	Service
	in        Request
	report    *Report
	keys      []string
	from, now time.Time
	visited   map[string]bool
	requests  int
	skipped   int
}

// collect goes from the owner's links to the local index and only then to the search API.
func (s Service) collect(ctx context.Context, in Request, r *Report, archive []db.ArticleFact, keys []string, from, now time.Time) {
	c := collector{Service: s, in: in, report: r, keys: keys, from: from, now: now, visited: map[string]bool{}}
	for _, raw := range in.URLs {
		c.read(ctx, db.ArticleFact{SourceURL: raw}, true)
	}
	for _, a := range archive {
		c.read(ctx, a, false)
	}
	if c.skipped > 0 {
		r.warn(fmt.Sprintf("Матеріалів зі стрічок пропущено: %d. Їхніх сайтів немає в переліку довірених.", c.skipped))
	}
	switch {
	case len(r.Usable()) >= minFacts:
	case in.Kind == "news":
		if !s.configured(true) {
			r.warn("Для новин додайте посилання або вкажіть новинні сайти у «Налаштування → Підключення»")
		}
	case in.Wiki:
		c.discover(ctx)
	}
}

func (c *collector) read(ctx context.Context, a db.ArticleFact, manual bool) {
	r := c.report
	if ctx.Err() != nil || len(r.articles) >= 8 {
		return
	}
	u, err := feeds.ResearchURL(a.SourceURL)
	if err != nil {
		r.warn("Відхилено адресу з параметрами або небезпечною схемою")
		return
	}
	if !manual && !c.allowed(u.Host, c.in.Kind == "news") {
		c.skipped++
		return
	}
	if c.visited[u.String()] {
		return
	}
	c.visited[u.String()] = true
	fresh := 24 * time.Hour
	if c.in.Kind == "news" {
		fresh = time.Hour
	}
	stamp, ok := date(a.ExtractedAt)
	if !ok || stamp.Before(c.now.Add(-fresh)) || feeds.IsHeadlineOnly(a.ExtractedText) {
		if c.requests >= maxRequests || c.Extract == nil {
			r.warn("Немає доступного тексту статті")
			return
		}
		c.requests++
		start := u.Host
		hop := func(host string) bool {
			return strings.TrimPrefix(host, "www.") == strings.TrimPrefix(start, "www.") ||
				!feeds.DifferentSites(host, start) && c.allowed(host, c.in.Kind == "news")
		}
		client := &http.Client{Transport: feeds.ResearchTransport(c.Transport, hop, "", false)}
		html, final, err := feeds.FetchArticleHTML(ctx, u.String(), []string{feeds.Site(start)}, client)
		if err != nil {
			r.warn("Статтю не завантажено: перевірте адресу або повторіть пізніше")
			return
		}
		asked := u.String()
		if u, err = feeds.ResearchURL(final); err != nil || u.String() != asked && c.visited[u.String()] {
			return
		}
		c.visited[u.String()] = true
		content, err := c.Extract(ctx, html, u.String(), a.Title)
		if err != nil {
			r.warn("Не вдалося прочитати статтю")
			return
		}
		a.ExtractedText, a.Author, a.ExtractedAt = content.Text, content.Author, db.FormatTime(c.now)
		if content.PublishedDate != "" {
			a.PublishedDate = content.PublishedDate
		}
	}
	text := feeds.TruncateText(feeds.SanitizeArticleText(a.ExtractedText), 16<<10)
	if feeds.IsHeadlineOnly(text) {
		r.warn("Заголовок без тексту не підтверджує тезу")
		return
	}
	published, dated := date(a.PublishedDate)
	if dated && (published.Before(c.from) || inFuture(a.PublishedDate, published, c.now, c.in.Zone)) || !dated && (c.in.Kind == "news" || a.PublishedDate != "") {
		r.warn("Неповна дата або матеріал поза обраним періодом")
		return
	}
	src := Source{URL: u.String(), Domain: u.Host, Author: clean(a.Author), Retrieved: a.ExtractedAt,
		Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(text))), Primary: listed(c.Primary, u.Host)}
	if dated {
		src.Published = a.PublishedDate
	}
	r.add(src, text, c.keys)
}

// discover asks MediaWiki for pages about the topic and reads the trusted sites they cite.
func (c *collector) discover(ctx context.Context) {
	r := c.report
	if c.Agent == "" {
		r.warn("Для пошуку MediaWiki вкажіть контакт у «Налаштування → Підключення»")
		return
	}
	if !c.configured(false) {
		r.warn("Пошук веде до першоджерел. Вкажіть довірені сайти у «Налаштування → Підключення»")
		return
	}
	lang := strings.Split(c.in.Language, "-")[0]
	if !slices.Contains(wikiLanguages, lang) {
		lang = "en"
	}
	type step struct{ lang, query string }
	steps := []step{}
	for _, q := range queries(c.in.Query) {
		steps = append(steps, step{lang, q})
	}
	english := ""
	for i := 0; i < len(steps) && i < 4; i++ {
		if ctx.Err() != nil || c.requests >= maxRequests {
			return
		}
		c.requests++
		links, title, err := c.search(ctx, steps[i].lang, steps[i].query)
		if err != nil {
			r.warn("MediaWiki тимчасово недоступна або обмежила пошук")
			return
		}
		if english == "" && title != "" && lang != "en" {
			english = title
			for _, q := range queries(title) {
				steps = append(steps, step{"en", q})
			}
		}
		for _, link := range links {
			c.read(ctx, db.ArticleFact{SourceURL: link}, false)
		}
		if len(r.Usable()) >= minFacts {
			return
		}
	}
	if len(r.articles) == 0 {
		r.warn("Пошук не знайшов матеріалів на довірених сайтах. Додайте посилання.")
	}
}
