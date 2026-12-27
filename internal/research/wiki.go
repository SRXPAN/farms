package research

import (
	"context"
	"encoding/json"
	"errors"
	"farms/internal/feeds"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

var wikiLanguages = []string{"uk", "en", "pl", "de", "fr", "es"}

// Gate keeps the calls to the search API serial and silent after its refusal, as its rules demand.
type Gate struct {
	slot  chan struct{}
	until time.Time
}

func NewGate() *Gate { return &Gate{slot: make(chan struct{}, 1)} }

func (g *Gate) enter(ctx context.Context, now time.Time) error {
	select {
	case g.slot <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if now.Before(g.until) {
		<-g.slot
		return errors.New("пошук на паузі")
	}
	return nil
}

// Only the public topic travels to Wikimedia. Brand instructions and the private angle stay local.
// The second query is broader: any of the words, or a close spelling of the only one.
func queries(topic string) []string {
	focus := terms(topic)
	if len(focus) == 0 {
		return []string{topic}
	}
	if len(focus) == 1 {
		return []string{topic, focus[0] + "~"}
	}
	return []string{topic, strings.Join(focus[:min(6, len(focus))], " OR ")}
}

type wikiPage struct {
	Index     int
	Extlinks  []struct{ URL string }
	Langlinks []struct{ Title string }
}

// MediaWiki external links are discovery hints. Only allowlisted articles can supply evidence.
// The title of the English page gives a query in the language of most sources.
func (s Service) search(ctx context.Context, lang, q string) (found []string, english string, err error) {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	if s.Gate != nil {
		if err = s.Gate.enter(ctx, now); err != nil {
			return nil, "", err
		}
		defer func() { <-s.Gate.slot }()
	}
	host := lang + ".wikipedia.org"
	values := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "generator": {"search"}, "gsrsearch": {q}, "gsrlimit": {"3"},
		"prop": {"extlinks|langlinks"}, "ellimit": {"max"}, "lllang": {"en"}, "lllimit": {"max"}, "maxlag": {"5"}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+host+"/w/api.php?"+values.Encode(), nil)
	if err != nil {
		return nil, "", err
	}
	client := http.Client{Timeout: feeds.DefaultArticleTimeout, Transport: feeds.ResearchTransport(s.Transport, func(h string) bool { return h == host }, s.Agent, true),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		s.pause(now, res)
		return nil, "", errors.New("пошук недоступний")
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var result struct {
		Error json.RawMessage
		Query struct {
			Pages []wikiPage
		}
	}
	if err != nil || len(data) > limit || json.Unmarshal(data, &result) != nil || result.Error != nil {
		s.pause(now, res)
		return nil, "", errors.New("неповна відповідь пошуку")
	}
	pages := result.Query.Pages
	slices.SortStableFunc(pages, func(a, b wikiPage) int { return a.Index - b.Index })
	for _, page := range pages {
		if english == "" && len(page.Langlinks) > 0 {
			english = feeds.FactField(page.Langlinks[0].Title)
		}
		for _, link := range page.Extlinks {
			u, err := feeds.ResearchURL(link.URL)
			if err == nil && s.allowed(u.Host, false) && !slices.Contains(found, u.String()) {
				found = append(found, u.String())
			}
		}
	}
	return found, english, nil
}

// pause respects Retry-After. Without it five minutes are more than the documented minimum.
func (s Service) pause(now time.Time, res *http.Response) {
	if s.Gate == nil {
		return
	}
	wait := 5 * time.Minute
	if sec, err := strconv.Atoi(res.Header.Get("Retry-After")); err == nil && sec > 0 {
		wait = min(time.Duration(sec)*time.Second, time.Hour)
	}
	s.Gate.until = now.Add(max(wait, 5*time.Second))
}
