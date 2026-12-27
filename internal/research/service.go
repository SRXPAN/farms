package research

import (
	"context"
	"encoding/json"
	"errors"
	"farms/internal/db"
	"farms/internal/feeds"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

type Service struct {
	Store                  *db.Store
	Extract                feeds.ExtractFunc
	Transport              http.RoundTripper
	Domains, Primary, News []string
	Agent                  string
	Gate                   *Gate
	Now                    func() time.Time
}

// listed accepts a host of the owner's list and its subdomains.
func listed(list []string, host string) bool {
	return slices.ContainsFunc(list, func(d string) bool {
		d = strings.TrimPrefix(d, "www.")
		return d != "" && (host == d || strings.HasSuffix(host, "."+d))
	})
}

func (s Service) allowed(host string, newsOnly bool) bool {
	return listed(s.Primary, host) || listed(s.News, host) || !newsOnly && listed(s.Domains, host)
}

func (s Service) configured(newsOnly bool) bool {
	return len(s.Primary)+len(s.News) > 0 || !newsOnly && len(s.Domains) > 0
}

// rulesVersion invalidates cached reports when the policy of this package changes.
const (
	rulesVersion = "e1.2"
	minFacts     = 2
	maxRequests  = 8
)

func (s Service) Run(ctx context.Context, in Request, state db.ResearchState, refresh bool) (Report, db.ResearchSnapshot, error) {
	var empty db.ResearchSnapshot
	in.URLs = slices.Clone(in.URLs)
	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now().UTC()
	}
	if err := in.normalize(now); err != nil {
		return Report{}, empty, err
	}
	from, until := in.interval(now)
	keys := roots(terms(in.Query))
	if len(keys) == 0 {
		keys = []string{in.Query}
	}
	archive, err := s.Store.ResearchArchive(ctx, in.Brand, keys)
	if err != nil {
		return Report{}, empty, err
	}
	// The private angle decides only the kind of the request, so orders with other angles share one report.
	topic := in
	topic.Angle = ""
	key := hash([]any{rulesVersion, topic, s.Domains, s.News, s.Primary, s.Agent != "", archive, now.Format(time.DateOnly)})
	var report Report
	if !refresh && state.Key == key {
		if json.Unmarshal([]byte(state.Report), &report) != nil || !report.Valid() {
			return Report{}, empty, errors.New("не вдалося прочитати докази, повторіть дослідження")
		}
		if end, ok := date(report.Until); ok && now.Before(end) {
			return report, db.ResearchSnapshot{Revision: state.Revision, Evidence: json.RawMessage(state.Report)}, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	report = Report{Kind: in.Kind, AsOf: db.FormatTime(now), From: db.FormatTime(from), Until: db.FormatTime(until)}
	if in.Kind != "fiction" {
		s.collect(ctx, in, &report, archive, keys, from, now)
	}
	if err := ctx.Err(); err != nil {
		return Report{}, empty, err
	}
	var before Report
	if json.Unmarshal([]byte(state.Report), &before) == nil && before.Valid() {
		report.keepIDs(before)
	}
	report.Ready = in.Kind == "fiction" || len(report.Usable()) >= minFacts
	if !report.Ready {
		report.Until = db.FormatTime(now.Add(5 * time.Minute))
		report.Warnings = append([]string{fmt.Sprintf("Перевірених фактів: %d із потрібних %d. Додайте першоджерело й повторіть перевірку.", len(report.Usable()), minFacts)}, report.Warnings...)
	}
	report.Version = hash(report)
	raw, err := json.Marshal(report)
	if err != nil {
		return Report{}, empty, err
	}
	state.Key, state.Report = key, string(raw)
	if err = s.Store.SaveResearch(ctx, in.Topic, state); err != nil {
		return Report{}, empty, err
	}
	return report, db.ResearchSnapshot{Revision: state.Revision + 1, Evidence: raw}, nil
}

func (r Report) Valid() bool {
	v := r.Version
	r.Version = ""
	return v != "" && hash(r) == v
}
