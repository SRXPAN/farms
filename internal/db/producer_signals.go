package db

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Only owner-defined labels leave the matcher. No source body, named account,
// URL query, comment or quoted instruction is sent to the writer.
type ProducerSignal struct {
	Topic     string   `json:"topic"`
	Region    string   `json:"region"`
	Language  string   `json:"language"`
	Sources   []string `json:"sources"`
	Recent    int      `json:"recent"`
	Base      int      `json:"base"`
	Questions int      `json:"questions"`
	Last      string   `json:"last"`
	Expires   string   `json:"expires"`
	Gap       bool     `json:"gap"`
}
type signalItem struct {
	title, origin, key, region, language string
	published, expires                   time.Time
}

func signalWords(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }), " ")
}

func groupSignals(items []signalItem, labels, existing, excluded []string, at time.Time) []ProducerSignal {
	// A topic of the goal is often in the catalogue too: one name counts a mention once.
	named := map[string]bool{}
	labels = slices.DeleteFunc(slices.Clone(labels), func(label string) bool {
		term := signalWords(label)
		twice := named[term]
		named[term] = true
		return twice
	})
	groups := map[string]*ProducerSignal{}
	seen := map[string]bool{}
	days := map[string]map[string]bool{}
	slices.SortStableFunc(items, func(a, b signalItem) int { return a.published.Compare(b.published) })
	for _, it := range items {
		if it.published.After(at) || it.published.Before(at.AddDate(0, 0, -14)) {
			continue
		}
		title := signalWords(it.title)
		if title == "" || matchesRule(title, excluded) {
			continue
		}
		scope := it.region + "\n" + it.language + "\n"
		if seen[scope+title] || seen[scope+"key:"+it.key] {
			continue
		}
		seen[scope+title], seen[scope+"key:"+it.key] = true, true
		for _, label := range labels {
			term := signalWords(label)
			if term == "" || matchesRule(planText(label), excluded) || !strings.Contains(" "+title+" ", " "+term+" ") {
				continue
			}
			key := scope + term
			if groups[key] == nil {
				gap := true
				for _, x := range existing {
					if strings.Contains(" "+signalWords(x)+" ", " "+term+" ") {
						gap = false
						break
					}
				}
				groups[key] = &ProducerSignal{Topic: label, Region: it.region, Language: it.language, Gap: gap}
				days[key] = map[string]bool{}
			}
			g := groups[key]
			if it.published.Before(at.AddDate(0, 0, -7)) {
				g.Base++
				continue
			}
			g.Recent++
			if strings.ContainsAny(it.title, "?？") {
				g.Questions++
			}
			if !slices.Contains(g.Sources, it.origin) {
				g.Sources = append(g.Sources, it.origin)
			}
			days[key][it.published.UTC().Format(time.DateOnly)] = true
			g.Last = FormatTime(it.published)
			expiry := it.published.Add(72 * time.Hour)
			if !it.expires.IsZero() && it.expires.Before(expiry) {
				expiry = it.expires
			}
			g.Expires = FormatTime(expiry)
		}
	}
	var keys []string
	for key, g := range groups {
		if g.Expires > FormatTime(at) && len(days[key]) >= 2 && g.Recent >= 2 && (g.Recent > g.Base || g.Questions >= 2) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	out := []ProducerSignal{}
	for _, k := range keys {
		out = append(out, *groups[k])
	}
	return out
}

func (s *Store) ProducerSignals(ctx context.Context, brand string, now time.Time) ([]ProducerSignal, error) {
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	v, err := readGoal(ctx, tx, brand, now)
	if err != nil {
		return nil, err
	}
	notes, err := topicMemories(ctx, tx, brand, "")
	if err != nil {
		return nil, err
	}
	labels := slices.Clone(v.Goal.Topics)
	var existing []string
	for _, n := range notes {
		existing = append(existing, n.Query)
		labels = append(labels, n.Query)
	}
	var items []signalItem
	rows, err := tx.QueryContext(ctx, `SELECT i.title,i.title_fp,f.provider,f.geo,b.language,i.published_at FROM feed_items i
 JOIN brand_feeds f ON f.id=i.feed_id AND f.brand_id=i.brand_id JOIN brands b ON b.id=i.brand_id
 WHERE i.brand_id=? AND f.status='ACTIVE' AND i.status!='DISMISSED' AND i.created_at<=? AND i.published_at>=? ORDER BY i.published_at,i.id`, brand, FormatTime(now), FormatTime(now.AddDate(0, 0, -15)))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item signalItem
		var stamp string
		if err = rows.Scan(&item.title, &item.key, &item.origin, &item.region, &item.language, &stamp); err != nil {
			rows.Close()
			return nil, err
		}
		item.published, _ = time.Parse(time.RFC3339, stamp)
		if item.key == "" {
			item.key = signalWords(item.title)
		}
		items = append(items, item)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// E1 research contributes only dated, explicitly listed public URLs from a
	// ready report. Dropping an URL removes its signal on the next read.
	rows, err = tx.QueryContext(ctx, `SELECT r.settings,r.report,b.market_country,b.language FROM topic_research r JOIN topics t ON t.id=r.topic_id
 JOIN brands b ON b.id=t.brand_id WHERE t.brand_id=? AND r.report!='' ORDER BY t.id`, brand)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw, settings, country, lang string
		if err = rows.Scan(&settings, &raw, &country, &lang); err != nil {
			return nil, err
		}
		var policy struct {
			URLs []string `json:"urls"`
		}
		var report struct {
			Ready   bool
			Until   string `json:"valid_until"`
			Sources []struct {
				ID        string
				URL       string `json:"source_url"`
				Published string `json:"published_date"`
				Digest    string `json:"sha256"`
			}
			Claims []struct {
				Text   string
				Proofs []struct{ Source string }
			}
		}
		if json.Unmarshal([]byte(settings), &policy) != nil || json.Unmarshal([]byte(raw), &report) != nil || !report.Ready {
			continue
		}
		until, _ := time.Parse(time.RFC3339, report.Until)
		if until.IsZero() {
			until, _ = time.Parse(time.DateOnly, report.Until)
		}
		if !until.After(now) {
			continue
		}
		for _, src := range report.Sources {
			u, e := url.Parse(src.URL)
			if e != nil || u.Hostname() == "" || !slices.Contains(policy.URLs, src.URL) || src.Digest == "" {
				continue
			}
			published, _ := time.Parse(time.DateOnly, src.Published)
			var facts string
			for _, claim := range report.Claims {
				for _, proof := range claim.Proofs {
					if proof.Source == src.ID {
						facts += " " + claim.Text
						break
					}
				}
			}
			items = append(items, signalItem{facts, "E1 · " + u.Hostname(), src.Digest, country, lang, published, until})
		}
	}
	return groupSignals(items, labels, existing, v.Goal.Exclude, now), rows.Err()
}
