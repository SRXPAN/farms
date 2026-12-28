package db

import (
	"context"
	"errors"
	"time"
)

// Equal windows end once even the latest allowed observation can have arrived.
type ProducerReview struct {
	At      string        `json:"at"`
	Metric  string        `json:"metric"`
	Hours   int           `json:"hours"`
	Ends    []string      `json:"ends"`
	Groups  []ReviewGroup `json:"groups"`
	Waiting int           `json:"waiting"`
}

type ReviewGroup struct {
	Account  string        `json:"account"`
	Platform string        `json:"platform"`
	Handle   string        `json:"handle"`
	Genre    string        `json:"genre"`
	Weeks    [3]ReviewWeek `json:"weeks"`
	Decline  bool          `json:"decline"`
	Repeated bool          `json:"repeated"`
}

type ReviewWeek struct {
	Median  *float64     `json:"median"`
	N       int          `json:"n"`
	Missing int          `json:"missing"`
	Posts   []ReviewPost `json:"posts"`
}

type ReviewPost struct {
	ID       string  `json:"id"`
	URL      string  `json:"url"`
	Title    string  `json:"title"`
	Posted   string  `json:"posted"`
	Observed *string `json:"observed"`
	Value    *int64  `json:"value"`
	Style    string  `json:"style"`
}

func (g *ReviewGroup) summarize() {
	var common string
	g.Repeated = g.Genre != ""
	for i := range g.Weeks {
		w := &g.Weeks[i]
		var values []float64
		counts := map[string]int{}
		for _, p := range w.Posts {
			if p.Value == nil {
				continue
			}
			values = append(values, float64(*p.Value))
			if p.Style != "" {
				counts[p.Style]++
			}
		}
		w.N = len(values)
		w.Missing = len(w.Posts) - w.N
		w.Median = median(values)
		var dominant string
		for style, n := range counts {
			if n*4 >= w.N*3 {
				dominant = style
			}
		}
		if i == 0 {
			common = dominant
		}
		if w.N < 3 || w.Missing > 0 || common == "" || dominant != common {
			g.Repeated = false
		}
	}
	// One low post or a single spike cannot establish a trend.
	g.Decline = false
	for _, w := range g.Weeks {
		if w.N < 3 || w.Missing > 0 || *w.Median < 0 {
			return
		}
	}
	a, b, c := *g.Weeks[0].Median, *g.Weeks[1].Median, *g.Weeks[2].Median
	g.Decline = g.Genre != "" && a > 0 && b > 0 && b <= a*0.85 && c <= b*0.85
}

// ProducerReviewAt shares observation precedence with FormatResultsAt.
// A shared variant counts once on each channel, never as a pooled sample.
func (s *Store) ProducerReviewAt(ctx context.Context, brand, account, metric string, hours int, at time.Time) (ProducerReview, error) {
	return readProducerReview(ctx, s.reader, brand, account, metric, hours, at)
}

func readProducerReview(ctx context.Context, q goalReader, brand, account, metric string, hours int, at time.Time) (ProducerReview, error) {
	out := ProducerReview{At: FormatTime(at), Hours: hours, Metric: metric, Groups: []ReviewGroup{}}
	if brand == "" || at.IsZero() || (hours != 24 && hours != 72 && hours != 168) ||
		(metric != "views" && metric != "retention" && metric != "subscribers") {
		return out, errors.New("Перевірте бренд, дату, вік відео й показник.")
	}
	var tolerance int
	if err := q.QueryRowContext(ctx, "SELECT tolerance FROM metric_ages WHERE hours=?", hours).Scan(&tolerance); err != nil {
		return out, err
	}
	end := at.UTC().Add(-time.Duration(hours)*time.Hour - time.Duration(tolerance)*time.Second)
	for i := -3; i <= 0; i++ {
		out.Ends = append(out.Ends, FormatTime(end.AddDate(0, 0, i*7)))
	}
	rows, err := q.QueryContext(ctx, historicalSamples+`
 SELECT e.account_id,e.platform,a.handle,coalesce(k.genre,''),e.id,coalesce(p.post_url,''),
 coalesce(nullif(ps.angle,''),ps.hook,''),e.published_at,m.collected_at,
 CASE ?5 WHEN 'retention' THEN m.retention_bp WHEN 'subscribers' THEN m.subscribers_delta ELSE m.views END,
 coalesce(k.show_style,'')
 FROM eligible e JOIN publications p ON p.id=e.id
 JOIN platform_accounts a ON a.id=e.account_id AND a.brand_id=e.brand_id
 LEFT JOIN publication_make k ON k.publication_id=e.id
 LEFT JOIN publication_snapshot ps ON ps.publication_id=e.id
 LEFT JOIN samples c ON c.publication_id=e.id AND c.hours=?4
 LEFT JOIN publication_metrics m ON m.id=c.metric_id
 WHERE e.published_at>?6 ORDER BY a.handle,e.account_id,k.genre,e.published_at,e.id`,
		brand, account, out.At, hours, metric, out.Ends[0])
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var group ReviewGroup
		var p ReviewPost
		if err = rows.Scan(&group.Account, &group.Platform, &group.Handle, &group.Genre, &p.ID, &p.URL, &p.Title, &p.Posted, &p.Observed, &p.Value, &p.Style); err != nil {
			return out, err
		}
		if p.Posted > out.Ends[3] {
			out.Waiting++
			continue
		}
		i := 0
		for p.Posted > out.Ends[i+1] {
			i++
		}
		n := len(out.Groups)
		if n == 0 || out.Groups[n-1].Account != group.Account || out.Groups[n-1].Genre != group.Genre {
			out.Groups = append(out.Groups, group)
		}
		w := &out.Groups[len(out.Groups)-1].Weeks[i]
		w.Posts = append(w.Posts, p)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	for i := range out.Groups {
		out.Groups[i].summarize()
	}
	return out, nil
}
