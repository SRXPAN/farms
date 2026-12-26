package feeds

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"farms/internal/db"
)

var (
	errNotFeed   = errors.New("це не RSS і не Atom")
	linkTagRe    = regexp.MustCompile(`(?is)<link\b[^>]*>`)
	attrRe       = regexp.MustCompile(`(?is)\b(rel|type|href)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	anyTagRe     = regexp.MustCompile(`(?s)<[^>]*>`)
	feedDateForm = []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST", time.DateTime, time.DateOnly}
)

// feedXML covers RSS 2.0, RSS 1.0 (items beside the channel) and Atom in one read.
type feedXML struct {
	XMLName xml.Name
	Channel []feedEntry `xml:"channel>item"`
	Items   []feedEntry `xml:"item"`
	Entries []feedEntry `xml:"entry"`
}

type feedEntry struct {
	Title string `xml:"title"`
	Links []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
	GUID        string `xml:"guid"`
	ID          string `xml:"id"`
	PubDate     string `xml:"pubDate"`
	DCDate      string `xml:"date"`
	Published   string `xml:"published"`
	Updated     string `xml:"updated"`
	Description string `xml:"description"`
	Summary     string `xml:"summary"`
}

// customPoller copies the poller with a transport that never reaches the local network: the address
// comes from the operator, its redirects and the feed link of its page do not.
func (p *Poller) customPoller() *Poller {
	if p.Client != nil {
		return p
	}
	out := *p
	out.Client = &http.Client{Timeout: 15 * time.Second, Transport: newSafeTransport(), CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > MaxArticleRedirects {
			return errors.New("забагато переадресацій")
		}
		_, err := db.CleanFeedURL(req.URL.String())
		return err
	}}
	return &out
}

// fetchCustom reads a feed by its own address. The address of a site works too: its page names the feed.
func (p *Poller) fetchCustom(ctx context.Context, address string) ([]db.FeedItem, error) {
	p = p.customPoller()
	body, err := p.get(ctx, address)
	if err != nil {
		return nil, err
	}
	items, err := parseFeed(body, address)
	if !errors.Is(err, errNotFeed) {
		return items, err
	}
	link := feedLink(body, address)
	if link == "" {
		return nil, errors.New("на цій сторінці немає RSS-стрічки")
	}
	if body, err = p.get(ctx, link); err != nil {
		return nil, err
	}
	return parseFeed(body, link)
}

func parseFeed(body []byte, base string) ([]db.FeedItem, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict, dec.Entity = false, xml.HTMLEntity
	var doc feedXML
	err := dec.Decode(&doc)
	switch strings.ToLower(doc.XMLName.Local) {
	case "rss", "rdf", "feed":
	default:
		return nil, errNotFeed
	}
	if err != nil {
		return nil, fmt.Errorf("пошкоджена RSS-стрічка: %w", err)
	}
	entries := append(append(doc.Channel, doc.Items...), doc.Entries...)
	out := make([]db.FeedItem, 0, maxItemsPerFeed)
	for _, e := range entries {
		title := plainText(e.Title)
		if len(out) >= maxItemsPerFeed || title == "" {
			continue
		}
		link := e.link(base)
		out = append(out, db.FeedItem{
			ExternalID: clip(first(e.GUID, e.ID, link, db.FeedTitleFingerprint(title)), 300), Title: clip(title, 300), URL: link,
			Summary: clip(plainText(first(e.Description, e.Summary)), 240), PublishedAt: feedDate(first(e.PubDate, e.Published, e.Updated, e.DCDate)),
		})
	}
	return out, nil
}

func (e feedEntry) link(base string) string {
	for _, l := range e.Links {
		if l.Rel != "" && l.Rel != "alternate" {
			continue
		}
		if abs := absolute(base, first(l.Href, l.Text)); abs != "" {
			return abs
		}
	}
	return ""
}

// feedLink finds <link rel="alternate" type="application/rss+xml" href="…"> of a site page.
func feedLink(page []byte, base string) string {
	for _, tag := range linkTagRe.FindAll(page, 200) {
		attr := map[string]string{}
		for _, m := range attrRe.FindAllSubmatch(tag, -1) {
			attr[strings.ToLower(string(m[1]))] = html.UnescapeString(first(string(m[2]), string(m[3]), string(m[4])))
		}
		kind := strings.ToLower(attr["type"])
		if strings.Contains(strings.ToLower(attr["rel"]), "alternate") && (strings.Contains(kind, "rss") || strings.Contains(kind, "atom")) {
			return absolute(base, attr["href"])
		}
	}
	return ""
}

func absolute(base, ref string) string {
	b, err := url.Parse(base)
	if err != nil || strings.TrimSpace(ref) == "" {
		return ""
	}
	u, err := b.Parse(strings.TrimSpace(ref))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return ""
	}
	return u.String()
}

func feedDate(raw string) string {
	for _, form := range feedDateForm {
		if at, err := time.Parse(form, raw); err == nil {
			return db.FormatTime(at.UTC())
		}
	}
	return ""
}

func plainText(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(anyTagRe.ReplaceAllString(html.UnescapeString(s), " "))), " ")
}

func first(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
