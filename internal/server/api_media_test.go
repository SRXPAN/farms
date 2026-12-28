package server

import (
	"net/http"
	"strings"
	"testing"
)

type searchView struct {
	Items []struct {
		Title, Author, Page, Licence, Terms string
	}
	Detail string
}

// A trial search names the origin, the author and the terms. A key that is not saved yet is enough for it.
func TestTrialSearch(t *testing.T) {
	s := connectFarm(t, "")
	f := fake(t, s, marker)
	var agents []string
	f.reply = func(r *http.Request, key string) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/w/api.php"):
			agents = append(agents, r.UserAgent())
			if strings.Contains(r.UserAgent(), "mailto") && r.URL.Query().Get("list") == "search" {
				return 200, `{"query":{"search":[{"title":"Київська Русь"}]}}`
			}
			return 200, `{"query":{"pages":[
{"index":2,"title":"File:Closed.webm","videoinfo":[{"descriptionurl":"https://commons.wikimedia.org/wiki/File:Closed.webm","extmetadata":{"LicenseShortName":{"value":"CC BY-NC 4.0"}}}]},
{"index":1,"title":"File:River in fog.webm","videoinfo":[{"descriptionurl":"https://commons.wikimedia.org/wiki/File:River.webm","duration":12,"extmetadata":{"LicenseShortName":{"value":"CC BY 4.0"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by/4.0"},"Artist":{"value":"<a href='x'>Ann &amp; Lee</a>"}}}]}]}}`
		case key != marker:
			return 401, ""
		case r.URL.Path == "/v1/videos/search":
			return 200, `{"videos":[{"url":"https://www.pexels.com/video/a-river-in-fog-1234/","duration":9,"user":{"name":"Ann Lee"}},{"url":"javascript:alert(1)"}]}`
		}
		return 200, `{"hits":[{"pageURL":"https://pixabay.com/videos/id-7/","tags":"river, fog","user":"bob","duration":8}]}`
	}
	search := func(check, query string, values map[string]string, want int) searchView {
		t.Helper()
		return decode[searchView](t, post(t, s, "/api/integrations/search", map[string]any{"check": check, "query": query, "values": values}, want))
	}
	search("stocks:pexels", "річка", nil, 409)
	search("stocks:pexels", "р", map[string]string{"PEXELS_API_KEY": marker}, 400)
	search("telegram", "річка", nil, 400)
	search("stocks:pexels", "річка", map[string]string{"PEXELS_API_KEY": "wrong"}, 422)
	got := search("stocks:pexels", "річка", map[string]string{"PEXELS_API_KEY": marker}, 200)
	if len(got.Items) != 1 || got.Items[0].Title != "a river in fog" || got.Items[0].Author != "Ann Lee" || got.Items[0].Licence != "Pexels License" || value(t, s, "PEXELS_API_KEY") != "" {
		t.Fatalf("%+v", got)
	}
	// Commons needs no key and does not offer files with closed terms.
	got = search("stocks:commons", "річка", nil, 200)
	if len(got.Items) != 1 || got.Items[0].Author != "Ann & Lee" || got.Items[0].Licence != "CC BY 4.0" || !strings.HasPrefix(got.Items[0].Terms, "https://") {
		t.Fatalf("%+v", got)
	}
	search("research", "Русь", nil, 409)
	got = search("research", "Русь", map[string]string{"RESEARCH_CONTACT": "me@example.com"}, 200)
	if len(got.Items) != 1 || got.Items[0].Page != "https://uk.wikipedia.org/wiki/%D0%9A%D0%B8%D1%97%D0%B2%D1%81%D1%8C%D0%BA%D0%B0_%D0%A0%D1%83%D1%81%D1%8C" {
		t.Fatalf("%+v", got)
	}
	if strings.Contains(agents[0], "@") || !strings.Contains(agents[len(agents)-1], "me@example.com") {
		t.Fatal("пошта надсилається не там", agents)
	}
	// Pixabay wants an answer to be kept for a day: the same question does not reach it twice.
	save(t, s, "stocks:pixabay", map[string]string{"PIXABAY_API_KEY": marker}, 200)
	f.keys()
	for range 3 {
		if got = search("stocks:pixabay", "Річка  в тумані", nil, 200); len(got.Items) != 1 || got.Items[0].Author != "bob" {
			t.Fatalf("%+v", got)
		}
	}
	if n := len(f.keys()); n != 1 {
		t.Fatal("запитів до Pixabay:", n)
	}
	// The quota is over: the reason is clear and the key stays.
	f.mu.Lock()
	f.reply = func(*http.Request, string) (int, string) { return 429, "" }
	f.mu.Unlock()
	if body := post(t, s, "/api/integrations/search", map[string]any{"check": "stocks:pixabay", "query": "море"}, 422); !strings.Contains(body, `"limit"`) || !strings.Contains(body, "вичерпано") {
		t.Fatal(body)
	}
	if value(t, s, "PIXABAY_API_KEY") != marker {
		t.Fatal("ключ зник через квоту")
	}
}

// Trusted sites are opened once each: a misspelled one is named, the others keep working.
func TestTrustedSitesAreChecked(t *testing.T) {
	s := connectFarm(t, "")
	f := fake(t, s)
	f.reply = func(r *http.Request, _ string) (int, string) { return 200, `{"query":{}}` }
	if body := save(t, s, "research", map[string]string{"RESEARCH_DOMAINS": "museum.example.org"}, 200); !strings.Contains(body, "Сайти відповідають: 1") {
		t.Fatal(body)
	}
	if body := save(t, s, "research", map[string]string{"RESEARCH_NEWS": "https://news.example.com/world"}, 422); !strings.Contains(body, "не схоже на адресу") {
		t.Fatal(body)
	}
	f.reply = func(r *http.Request, _ string) (int, string) { return 503, "" }
	if body := save(t, s, "research", map[string]string{"RESEARCH_CONTACT": "me@example.com"}, 422); !strings.Contains(body, "museum.example.org") {
		t.Fatal(body)
	}
	post(t, s, "/api/integrations/disconnect", map[string]string{"check": "stocks:commons"}, 400)
}
