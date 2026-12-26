package feeds

import (
	"context"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"farms/internal/db"
)

const (
	articleRecordTimeout = 40 * time.Second // fetch (10 s) + adapter (30 s)
	maxStoredFactBytes   = 16 << 10
	maxFactFieldBytes    = 300
	maxBrokenRunes       = 20 // more replacement characters than this means a non-UTF-8 page
)

// ArticleContent is what the extractor read from one page.
type ArticleContent struct {
	Title, Author, PublishedDate, Text string
}

// ExtractFunc turns fetched HTML into article facts. The pipeline package supplies the Trafilatura
// adapter; it is injected here because pipeline already imports feeds.
type ExtractFunc func(ctx context.Context, html, sourceURL, fallbackTitle string) (ArticleContent, error)

// secondLevelZones are the common registry labels in front of a two-letter country zone (co.uk, com.ua).
var secondLevelZones = map[string]bool{
	"ac": true, "co": true, "com": true, "edu": true, "gov": true, "in": true, "kiev": true,
	"kyiv": true, "lviv": true, "ne": true, "net": true, "or": true, "org": true,
}

// articleSite is the registrable site of a host: the article may redirect inside it and nowhere else.
func articleSite(host string) string {
	labels := strings.Split(normalizeHost(host), ".")
	keep := 2
	if n := len(labels); n > 2 && len(labels[n-1]) == 2 && secondLevelZones[labels[n-2]] {
		keep = 3
	}
	if len(labels) <= keep {
		return strings.Join(labels, ".")
	}
	return strings.Join(labels[len(labels)-keep:], ".")
}

// RecordArticleFact stores the primary-source facts of a promoted feed item. Every failure (unsafe URL,
// network, missing adapter, thin page) leaves a headline_only row, so the script gets the rule against
// invented details. Raw HTML is never stored. The page is fetched and parsed outside any transaction.
func (p *Poller) RecordArticleFact(ctx context.Context, store *db.Store, it db.FeedItem, now time.Time) {
	link := strings.TrimSpace(it.URL)
	u, err := url.Parse(link)
	if err != nil || u.Hostname() == "" {
		return // GetArticleFactByTopic reports such items as headline_only
	}
	if old, gErr := store.GetArticleFact(ctx, it.ID); gErr == nil && !old.HeadlineOnly {
		return
	}
	fact := db.ArticleFact{
		FeedItemID: it.ID, SourceURL: link, Domain: normalizeHost(u.Hostname()),
		Title: FactField(it.Title), HeadlineOnly: true,
	}
	if p.Extract != nil {
		p.readArticle(ctx, &fact, articleSite(u.Hostname()))
	}
	_ = store.UpsertArticleFact(ctx, fact, now)
}

func (p *Poller) readArticle(ctx context.Context, fact *db.ArticleFact, site string) {
	ctx, cancel := context.WithTimeout(ctx, articleRecordTimeout)
	defer cancel()
	html, finalURL, err := FetchArticleHTML(ctx, fact.SourceURL, []string{site}, p.Client)
	if err != nil {
		return
	}
	html = strings.ToValidUTF8(html, "\uFFFD")
	if strings.Count(html, "\uFFFD") > maxBrokenRunes {
		return
	}
	got, err := p.Extract(ctx, html, finalURL, fact.Title)
	if err != nil {
		return
	}
	text := TruncateText(SanitizeArticleText(got.Text), maxStoredFactBytes)
	if IsHeadlineOnly(text) {
		return
	}
	fact.SourceURL, fact.ExtractedText, fact.HeadlineOnly = finalURL, text, false
	fact.Author, fact.PublishedDate = FactField(got.Author), FactField(got.PublishedDate)
	if title := FactField(got.Title); title != "" {
		fact.Title = title
	}
}

// FactField cleans a one-line value: a line break inside a title must not fake another field.
func FactField(s string) string {
	return TruncateText(strings.Join(strings.Fields(SanitizeArticleText(s)), " "), maxFactFieldBytes)
}

// TruncateText cuts s to at most limit bytes on a rune boundary, at the last space when one is near.
func TruncateText(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if sp := strings.LastIndexAny(s[:cut], " \n"); sp > cut*3/4 {
		cut = sp
	}
	return strings.TrimSpace(s[:cut])
}
