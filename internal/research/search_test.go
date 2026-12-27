package research

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/feeds"
)

func run(t *testing.T, svc Service, in Request, refresh bool) Report {
	t.Helper()
	st, err := svc.Store.ResearchState(context.Background(), in.Topic)
	if err != nil {
		t.Fatal(err)
	}
	r, _, err := svc.Run(context.Background(), in, st, refresh)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func warned(r Report, part string) bool {
	return strings.Contains(strings.Join(r.Warnings, "\n"), part)
}

// A Ukrainian topic is searched in Ukrainian first, then by the title of the English page.
func TestSearchUsesBothLanguages(t *testing.T) {
	svc, in := fixture(t)
	in.Query, in.Language = "Маяк Ліхтар", "uk-UA"
	var asked []string
	svc.Transport = round(func(req *http.Request) (*http.Response, error) {
		q := req.URL.Query()
		if !strings.HasSuffix(req.URL.Host, ".wikipedia.org") {
			return reply("text/html", "Lantern lighthouse stands near the bridge since 1890. The Маяк Ліхтар name means Lantern lighthouse in Ukrainian."), nil
		}
		if req.Header.Get("User-Agent") != svc.Agent || q.Get("maxlag") != "5" {
			t.Error("etiquette", req.Header, q)
		}
		asked = append(asked, req.URL.Host[:2]+":"+q.Get("gsrsearch"))
		if req.URL.Host == "uk.wikipedia.org" {
			return reply("application/json", `{"query":{"pages":[{"index":2,"langlinks":[{"title":"Wrong"}]},{"index":1,"langlinks":[{"title":"Lantern Lighthouse"}]}]}}`), nil
		}
		return reply("application/json", `{"query":{"pages":[{"extlinks":[{"url":"https://www.city.example.org/light?utm_source=wiki"}]}]}}`), nil
	})
	r := run(t, svc, in, false)
	if got := strings.Join(asked, "|"); got != "uk:маяк ліхтар|uk:маяк OR ліхтар|en:Lantern Lighthouse|en:lantern OR lighthouse" {
		t.Fatal(got)
	}
	if len(r.Sources) != 1 || r.Sources[0].URL != "https://www.city.example.org/light" || !r.Sources[0].Primary {
		t.Fatalf("%+v %v", r.Sources, r.Warnings)
	}
}

func TestSearchNeedsTrustedSites(t *testing.T) {
	svc, in := fixture(t) // the transport fails the test on any request
	svc.Primary = nil
	if r := run(t, svc, in, false); r.Ready || !warned(r, "довірені сайти") {
		t.Fatal(r.Warnings)
	}
	in.Kind = "news"
	if r := run(t, svc, in, true); r.Ready || !warned(r, "новинні сайти") {
		t.Fatal(r.Warnings)
	}
	in.Kind, svc.Agent, svc.Domains = "explain", "", []string{"city.example.org"}
	if r := run(t, svc, in, true); r.Ready || !warned(r, "вкажіть контакт") {
		t.Fatal(r.Warnings)
	}
}

// After a refusal the search stays silent for the time the server asked for, even on a manual repeat.
func TestRefusedSearchPauses(t *testing.T) {
	svc, in := fixture(t)
	svc.Gate = NewGate()
	clockNow := now
	svc.Now = func() time.Time { return clockNow }
	calls := 0
	svc.Transport = round(func(req *http.Request) (*http.Response, error) {
		calls++
		res := reply("application/json", `{}`)
		res.StatusCode = 429
		res.Header.Set("Retry-After", "600")
		return res, nil
	})
	for _, step := range []struct {
		wait time.Duration
		want int
	}{{0, 1}, {9 * time.Minute, 1}, {2 * time.Minute, 2}} {
		clockNow = clockNow.Add(step.wait)
		if r := run(t, svc, in, true); r.Ready || calls != step.want || !warned(r, "MediaWiki") {
			t.Fatal(step, calls, r.Warnings)
		}
	}
}

func TestRedirectStaysOnTheSite(t *testing.T) {
	for target, want := range map[string]bool{
		"https://www.city.example.org/news": true, "https://city.example.org/moved": true,
		"https://other.example.net/news": false, "https://www.city.example.org/news?session=1": false, "http://city.example.org/news": false,
	} {
		svc, in := fixture(t)
		in.Wiki, in.URLs = false, []string{"https://city.example.org/news?utm_campaign=x&fbclid=1#top"}
		svc.Primary = []string{"www.city.example.org"}
		svc.Transport = round(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() == "https://city.example.org/news" {
				res := reply("text/html", "")
				res.StatusCode = 301
				res.Header.Set("Location", target)
				return res, nil
			}
			return reply("text/html", cityPage), nil
		})
		if r := run(t, svc, in, false); r.Ready != want || want && r.Sources[0].URL != target {
			t.Errorf("%s: %v %v", target, r.Sources, r.Warnings)
		}
	}
	if _, err := feeds.ResearchURL("https://city.example.org/n?utm_source=a&key=b"); err == nil {
		t.Fatal("an unknown parameter was accepted")
	}
}

// Another angle reuses the report. Another brand never sees it, nor the archive of the first one.
func TestReportIsSharedInsideOneBrand(t *testing.T) {
	svc, in := fixture(t)
	ctx := context.Background()
	in.Wiki, in.URLs = false, []string{"https://city.example.org/news"}
	calls := 0
	svc.Transport = round(func(*http.Request) (*http.Response, error) { calls++; return reply("text/html", cityPage), nil })
	version := run(t, svc, in, false).Version
	for _, angle := range []string{"for drivers", "for children", "private client brief"} {
		in.Angle = angle
		if r := run(t, svc, in, false); r.Version != version || calls != 1 {
			t.Fatal(angle, calls)
		}
	}
	if _, err := svc.Store.Writer().Exec(`INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,created_at,updated_at) VALUES('b2','b2','C','n','en-US','US','UTC',?1,?1)`, db.FormatTime(now)); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO brand_feeds(id,brand_id,provider,target,created_at,updated_at) VALUES('feed','b1','hackernews','ai',?1,?1)`,
		`INSERT INTO feed_items(id,feed_id,brand_id,external_id,title,title_fp,url,created_at) VALUES('i','feed','b1','1','Lantern','fp','https://city.example.org/n',?1)`,
	} {
		if _, err := svc.Store.Writer().Exec(q, db.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
	}
	other, err := svc.Store.CreateTopic(ctx, "b2", "Lantern", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	in.Brand, in.Topic, in.URLs = "b2", other.ID, nil
	if r := run(t, svc, in, false); r.Ready || len(r.Sources) != 0 || calls != 1 {
		t.Fatal(r, calls)
	}
}

func TestParallelRunsKeepOneRevision(t *testing.T) {
	svc, in := fixture(t)
	in.Wiki, in.URLs = false, []string{"https://city.example.org/news"}
	svc.Transport = round(func(*http.Request) (*http.Response, error) { return reply("text/html", cityPage), nil })
	var done, stale atomic.Int32
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			_, _, err := svc.Run(context.Background(), in, db.ResearchState{}, true)
			switch {
			case err == nil:
				done.Add(1)
			case errors.Is(err, db.ErrResearchChanged):
				stale.Add(1)
			}
		})
	}
	wg.Wait()
	if st, _ := svc.Store.ResearchState(context.Background(), in.Topic); done.Load() != 1 || stale.Load() != 1 || st.Revision != 1 {
		t.Fatal(done.Load(), stale.Load(), st.Revision)
	}
}

// Cancelling in the middle of a page stores nothing, so the next order starts clean.
func TestCancelledRunLeavesNoState(t *testing.T) {
	svc, in := fixture(t)
	in.Wiki, in.URLs = false, []string{"https://city.example.org/news", "https://city.example.org/second"}
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	svc.Transport = round(func(*http.Request) (*http.Response, error) { calls++; cancel(); return nil, context.Canceled })
	if _, _, err := svc.Run(ctx, in, db.ResearchState{}, false); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
	if st, err := svc.Store.ResearchState(context.Background(), in.Topic); err != nil || st.Revision != 0 {
		t.Fatal(st, err)
	}
}

func TestRequestLimit(t *testing.T) {
	svc, in := fixture(t)
	for _, n := range []string{"1", "2", "3", "4", "5", "6"} {
		in.URLs = append(in.URLs, "https://city.example.org/"+n)
	}
	calls := 0
	svc.Transport = round(func(req *http.Request) (*http.Response, error) {
		calls++
		if strings.HasSuffix(req.URL.Host, "wikipedia.org") {
			return reply("application/json", `{"query":{"pages":[{"extlinks":[{"url":"https://city.example.org/a"},{"url":"https://city.example.org/b"},{"url":"https://city.example.org/c"}]}]}}`), nil
		}
		res := reply("text/html", "")
		res.StatusCode = 404
		return res, nil
	})
	if r := run(t, svc, in, false); r.Ready || calls != maxRequests {
		t.Fatal(calls, r.Warnings)
	}
}
