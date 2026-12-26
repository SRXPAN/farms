package feeds

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

const rssBody = `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom"><channel>
<atom:link href="https://site.example/rss" rel="self"/><title>Site</title>
<item><title><![CDATA[Нова <b>гра</b> &amp; патч]]></title><link>/news/1</link><guid>n1</guid><pubDate>Fri, 25 Dec 2026 10:00:00 +0200</pubDate><description>&lt;p&gt;Опис&nbsp;новини&lt;/p&gt;</description></item>
<item><title> </title><link>/news/2</link></item></channel></rss>`

func TestCustomFeedReadsRSSAtomAndSitePage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			fmt.Fprint(w, rssBody)
		case "/atom":
			fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>A</title><entry><title>Entry</title><id>e1</id><link rel="edit" href="/edit"/><link href="/e/1"/><updated>2026-12-25T08:00:00Z</updated><summary>S</summary></entry></feed>`)
		case "/":
			fmt.Fprint(w, `<!doctype html><html><head><link rel=stylesheet href=/a.css><link type='application/rss+xml' rel='alternate' href='/rss'></head><body><p>hi<br></body></html>`)
		case "/plain":
			fmt.Fprint(w, `<!doctype html><html><head><title>x</title></head></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	p := &Poller{Client: srv.Client()}
	fetch := func(path string) ([]db.FeedItem, error) {
		return p.Fetch(context.Background(), db.BrandFeed{Provider: db.FeedCustom, Target: srv.URL + path})
	}
	for _, path := range []string{"/rss", "/"} {
		items, err := fetch(path)
		if err != nil || len(items) != 1 {
			t.Fatalf("%s: %+v %v", path, items, err)
		}
		it := items[0]
		if it.Title != "Нова гра & патч" || it.URL != srv.URL+"/news/1" || it.ExternalID != "n1" || it.Summary != "Опис новини" || it.PublishedAt != "2026-12-25T08:00:00.000Z" {
			t.Fatalf("%s: %+v", path, it)
		}
	}
	if items, err := fetch("/atom"); err != nil || len(items) != 1 || items[0].URL != srv.URL+"/e/1" || items[0].ExternalID != "e1" {
		t.Fatalf("%+v %v", items, err)
	}
	if _, err := fetch("/plain"); err == nil || !strings.Contains(err.Error(), "немає RSS") {
		t.Fatal(err)
	}
	// Without a test client the poller refuses the local network, whatever the address says.
	if _, err := (&Poller{}).Fetch(context.Background(), db.BrandFeed{Provider: db.FeedCustom, Target: srv.URL + "/rss"}); err == nil {
		t.Fatal("a feed on the local network was read")
	}
}

func TestPollHonorsManualModeAndFeedDrafts(t *testing.T) {
	ctx := context.Background()
	store, err := db.Open(filepath.Join(t.TempDir(), "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	b, err := store.CreateBrand(ctx, db.Brand{Name: "B", Slug: "b", Niche: "n", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	f, err := store.AddBrandFeed(ctx, b.ID, db.FeedCustom, "site.example/rss", "", 0, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetBrandFeedAutoDraft(ctx, f.ID, false, now); err != nil {
		t.Fatal(err)
	}
	if err := store.ApplyStudioPatch(ctx, b.ID, db.StudioPatch{Sources: []byte(`{"poll_every_min":0}`)}, now); err != nil {
		t.Fatal(err)
	}
	p := &Poller{Now: func() time.Time { return now }, PerFeed: true, Client: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		rec.WriteString(rssBody)
		return rec.Result(), nil
	})}}
	if rep, err := p.PollAll(ctx, store, false, true); err != nil || rep.Polled != 0 {
		t.Fatalf("«Вручну» must stop scheduled checks: %+v %v", rep, err)
	}
	if rep, err := p.PollAll(ctx, store, true, true); err != nil || rep.Polled != 1 || rep.Added != 1 || rep.Promoted != 0 {
		t.Fatalf("%+v %v", rep, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
