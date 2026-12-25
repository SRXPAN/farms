// Package feeds polls free open-source news and trend APIs using Go stdlib only ($0 cost).
package feeds

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"farms/internal/db"
)

const (
	maxBodyBytes    = 2 << 20
	maxItemsPerFeed = 10
	userAgent       = "FarmOrchestrator/1.0 (+local-open-source-feeds)"
)

// Poller fetches items from free open-source trend/news endpoints and deduplicates them in SQLite.
type Poller struct {
	Client           *http.Client
	Now              func() time.Time
	GamerPowerBase   string
	SteamBase        string
	HackerNewsBase   string
	RedditBase       string
	GoogleTrendsBase string
}

// PollReport summarizes one polling pass across active brand feeds.
type PollReport struct {
	Polled   int      `json:"polled"`
	Added    int      `json:"added"`
	Promoted int      `json:"promoted"`
	Errors   []string `json:"errors,omitempty"`
}

func (p *Poller) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func (p *Poller) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now().UTC()
}

func (p *Poller) base(override, def string) string {
	if strings.TrimSpace(override) != "" {
		return strings.TrimRight(override, "/")
	}
	return def
}

func (p *Poller) get(ctx context.Context, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, application/xml, text/xml, */*")
	res, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, maxBodyBytes))
}

// Fetch retrieves raw items from one configured feed provider.
func (p *Poller) Fetch(ctx context.Context, f db.BrandFeed) ([]db.FeedItem, error) {
	switch f.Provider {
	case "gamerpower":
		return p.fetchGamerPower(ctx, f.Target)
	case "steam_news":
		return p.fetchSteamNews(ctx, f.Target)
	case "hackernews":
		return p.fetchHackerNews(ctx, f.Target)
	case "reddit_json":
		return p.fetchReddit(ctx, f.Target)
	case "google_trends_rss":
		return p.fetchGoogleTrends(ctx, f.Geo)
	default:
		return nil, fmt.Errorf("невідомий провайдер фіду %q", f.Provider)
	}
}

// PollAll polls due (or all active when manual=true) brand feeds, deduplicates into SQLite,
// and counts automatic promotions separately from optional draft creation.
func (p *Poller) PollAll(ctx context.Context, store *db.Store, manual, autoDraft bool) (PollReport, error) {
	var rep PollReport
	list, err := store.ListBrandFeeds(ctx)
	if err != nil {
		return rep, err
	}
	now := p.now()
	for _, f := range list {
		if ctx.Err() != nil {
			return rep, ctx.Err()
		}
		if f.Status != "ACTIVE" || !f.BrandActive {
			continue
		}
		if !manual && f.LastPolledAt != "" {
			if last, e := db.ParseTime(f.LastPolledAt); e == nil && now.Sub(last) < time.Duration(f.PollIntervalMin)*time.Minute {
				continue
			}
		}
		rep.Polled++
		raw, fErr := p.Fetch(ctx, f)
		if fErr != nil {
			_ = store.MarkFeedPolled(ctx, f.ID, fErr.Error(), now)
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s (%s): %v", f.Provider, f.Target, fErr))
			continue
		}
		added, uErr := store.UpsertFeedItems(ctx, f, raw, now)
		if uErr != nil {
			_ = store.MarkFeedPolled(ctx, f.ID, uErr.Error(), now)
			rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %v", f.ID, uErr))
			continue
		}
		_ = store.MarkFeedPolled(ctx, f.ID, "", now)
		rep.Added += len(added)
		if f.AutoAutopilot {
			for _, it := range added {
				if it.TopicID != "" {
					p.recordPromotedFact(ctx, store, it, now)
					rep.Promoted++
				}
			}
			continue
		}
		// Scheduled polls (manual=false) honor each feed's AutoDraft flag;
		// manual polls promote whenever autoDraft is explicitly requested.
		if autoDraft && (manual || f.AutoDraft) {
			for i, it := range added {
				if i >= 2 { // bound auto-draft creation per feed poll
					break
				}
				if _, pErr := store.PromoteFeedItemToTopic(ctx, it.ID, now); pErr == nil {
					p.recordPromotedFact(ctx, store, it, now)
					rep.Promoted++
				}
			}
		}
	}
	return rep, nil
}

// recordPromotedFact stores sanitized article facts for a promoted feed item when its URL passes
// public allowlist checks; otherwise it persists a headline_only record so storyboard generation
// applies the anti-hallucination rule without failing the poll.
func (p *Poller) recordPromotedFact(ctx context.Context, store *db.Store, it db.FeedItem, now time.Time) {
	if strings.TrimSpace(it.URL) == "" {
		return
	}
	u, err := url.Parse(strings.TrimSpace(it.URL))
	if err != nil || u.Hostname() == "" {
		return
	}
	domain := strings.ToLower(u.Hostname())
	fact := db.ArticleFact{
		FeedItemID:   it.ID,
		SourceURL:    strings.TrimSpace(it.URL),
		Domain:       domain,
		Title:        strings.TrimSpace(it.Title),
		HeadlineOnly: true,
	}
	if _, vErr := ValidateArticleURL(it.URL, []string{domain}); vErr == nil {
		if rawHTML, finalURL, fErr := FetchArticleHTML(ctx, it.URL, []string{domain}, p.Client); fErr == nil {
			clean := SanitizeArticleText(rawHTML)
			if !IsHeadlineOnly(clean) {
				fact.SourceURL = finalURL
				fact.ExtractedText = clean
				fact.HeadlineOnly = false
			}
		}
	}
	_ = store.UpsertArticleFact(ctx, fact, now)
}

func (p *Poller) fetchGamerPower(ctx context.Context, platform string) ([]db.FeedItem, error) {
	u := p.base(p.GamerPowerBase, "https://www.gamerpower.com/api/giveaways")
	if platform != "" {
		u += "?platform=" + url.QueryEscape(platform)
	}
	body, err := p.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID          int    `json:"id"`
		Title       string `json:"title"`
		Description string `json:"description"`
		URL         string `json:"open_giveaway_url"`
		Published   string `json:"published_date"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, err
	}
	out := make([]db.FeedItem, 0, min(len(rows), maxItemsPerFeed))
	for _, r := range rows {
		if len(out) >= maxItemsPerFeed {
			break
		}
		out = append(out, db.FeedItem{
			ExternalID: strconv.Itoa(r.ID), Title: r.Title, URL: r.URL,
			Summary: clip(r.Description, 240), PublishedAt: r.Published,
		})
	}
	return out, nil
}

func (p *Poller) fetchSteamNews(ctx context.Context, appID string) ([]db.FeedItem, error) {
	if appID == "" {
		return nil, errors.New("missing Steam appid")
	}
	u := fmt.Sprintf("%s/ISteamNews/GetNewsForApp/v2/?appid=%s&count=%d&maxlength=260",
		p.base(p.SteamBase, "https://api.steampowered.com"), url.QueryEscape(appID), maxItemsPerFeed)
	body, err := p.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp struct {
		AppNews struct {
			Items []struct {
				GID      string `json:"gid"`
				Title    string `json:"title"`
				URL      string `json:"url"`
				Contents string `json:"contents"`
				Date     int64  `json:"date"`
			} `json:"newsitems"`
		} `json:"appnews"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	out := make([]db.FeedItem, 0, len(resp.AppNews.Items))
	for _, it := range resp.AppNews.Items {
		pub := ""
		if it.Date > 0 {
			pub = db.FormatTime(time.Unix(it.Date, 0).UTC())
		}
		out = append(out, db.FeedItem{
			ExternalID: it.GID, Title: it.Title, URL: it.URL, Summary: clip(it.Contents, 240), PublishedAt: pub,
		})
	}
	return out, nil
}

func (p *Poller) fetchHackerNews(ctx context.Context, keyword string) ([]db.FeedItem, error) {
	base := p.base(p.HackerNewsBase, "https://hacker-news.firebaseio.com/v0")
	body, err := p.get(ctx, base+"/topstories.json")
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := json.Unmarshal(body, &ids); err != nil {
		return nil, err
	}
	kw := strings.ToLower(strings.TrimSpace(keyword))
	scanLimit := min(len(ids), 20)
	var out []db.FeedItem
	for _, id := range ids[:scanLimit] {
		if len(out) >= maxItemsPerFeed || ctx.Err() != nil {
			break
		}
		raw, err := p.get(ctx, fmt.Sprintf("%s/item/%d.json", base, id))
		if err != nil {
			continue
		}
		var item struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
			URL   string `json:"url"`
			Time  int64  `json:"time"`
			Score int    `json:"score"`
		}
		if json.Unmarshal(raw, &item) != nil || strings.TrimSpace(item.Title) == "" {
			continue
		}
		if kw != "" && !strings.Contains(strings.ToLower(item.Title), kw) {
			continue
		}
		link := item.URL
		if link == "" {
			link = fmt.Sprintf("https://news.ycombinator.com/item?id=%d", item.ID)
		}
		pub := ""
		if item.Time > 0 {
			pub = db.FormatTime(time.Unix(item.Time, 0).UTC())
		}
		out = append(out, db.FeedItem{
			ExternalID: strconv.FormatInt(item.ID, 10), Title: item.Title, URL: link,
			Summary: fmt.Sprintf("HN score %d", item.Score), PublishedAt: pub,
		})
	}
	return out, nil
}

func (p *Poller) fetchReddit(ctx context.Context, sub string) ([]db.FeedItem, error) {
	u := fmt.Sprintf("%s/r/%s/hot.json?limit=%d", p.base(p.RedditBase, "https://www.reddit.com"), url.PathEscape(sub), maxItemsPerFeed)
	body, err := p.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Data struct {
			Children []struct {
				Data struct {
					ID        string  `json:"id"`
					Title     string  `json:"title"`
					Permalink string  `json:"permalink"`
					Selftext  string  `json:"selftext"`
					Created   float64 `json:"created_utc"`
					Stickied  bool    `json:"stickied"`
				} `json:"data"`
			} `json:"children"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	var out []db.FeedItem
	for _, ch := range resp.Data.Children {
		if len(out) >= maxItemsPerFeed {
			break
		}
		d := ch.Data
		if d.Stickied || strings.TrimSpace(d.Title) == "" {
			continue
		}
		pub := ""
		if d.Created > 0 {
			pub = db.FormatTime(time.Unix(int64(d.Created), 0).UTC())
		}
		out = append(out, db.FeedItem{
			ExternalID: d.ID, Title: d.Title, URL: "https://www.reddit.com" + d.Permalink,
			Summary: clip(d.Selftext, 240), PublishedAt: pub,
		})
	}
	return out, nil
}

func (p *Poller) fetchGoogleTrends(ctx context.Context, geo string) ([]db.FeedItem, error) {
	if geo == "" {
		geo = "US"
	}
	u := fmt.Sprintf("%s?geo=%s", p.base(p.GoogleTrendsBase, "https://trends.google.com/trending/rss"), url.QueryEscape(geo))
	body, err := p.get(ctx, u)
	if err != nil {
		return nil, err
	}
	var rss struct {
		Items []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			PubDate string `xml:"pubDate"`
			Desc    string `xml:"description"`
		} `xml:"channel>item"`
	}
	if err := xml.Unmarshal(body, &rss); err != nil {
		return nil, err
	}
	out := make([]db.FeedItem, 0, min(len(rss.Items), maxItemsPerFeed))
	for _, it := range rss.Items {
		if len(out) >= maxItemsPerFeed || strings.TrimSpace(it.Title) == "" {
			break
		}
		ext := geo + ":" + db.FeedTitleFingerprint(it.Title)
		out = append(out, db.FeedItem{
			ExternalID: ext, Title: it.Title, URL: it.Link, Summary: clip(it.Desc, 240), PublishedAt: it.PubDate,
		})
	}
	return out, nil
}

func clip(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}
