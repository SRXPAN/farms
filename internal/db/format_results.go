package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"farms/internal/ab"
)

// FormatTraits are the parts of a video that are compared, in the order they are shown.
var FormatTraits = []string{"hook", "show", "voice", "host", "length", "pace", "cta"}

// FormatGroup is one kind of videos measured at the same age. Nil means that nobody has the number.
type FormatGroup struct {
	Platform  string   `json:"platform"`
	BrandID   string   `json:"brand_id"`
	Genre     string   `json:"genre"`
	Videos    int      `json:"videos"`
	Views     *float64 `json:"median_views"`
	Retention *float64 `json:"median_retention_bp"` // average share viewed, only from the author's own numbers
	Subs      *float64 `json:"median_subscribers"`
	Measured  int      `json:"with_retention"`
}

// FormatAge compares videos of one age.
type FormatAge struct {
	Hours     int           `json:"hours"`
	Groups    []FormatGroup `json:"groups"`
	Views     []ab.Result   `json:"views"`
	Retention []ab.Result   `json:"retention"`
}

// FormatResults is what published videos of the same age and genre say about their parts. Private tests, late
// measures, repeats of one video and videos published before their make was kept are left out.
type FormatResults struct {
	MinSample int         `json:"min_sample"`
	Ages      []FormatAge `json:"ages"`
	Skipped   int         `json:"skipped"` // public videos without a complete description or a measure of any age
	NoSource  []string    `json:"no_source"`
}

// noSource are the numbers no connected service gives. They are never estimated from the views.
var noSource = []string{"утримання на початку", "додивляння до кінця", "повтори перегляду", "кліки та дохід за однаковий вік відео"}

// FormatResults reads every brand, or one.
func (s *Store) FormatResults(ctx context.Context, brand string) (FormatResults, error) {
	return s.formatResults(ctx, `WITH eligible AS (
 SELECT p.id,p.variant_id,p.platform,p.published_at,v.brand_id FROM publications p JOIN variants v ON v.id=p.variant_id
 WHERE p.status='PUBLISHED' AND p.studio_visibility='public' AND (?1='' OR v.brand_id=?1)
), samples AS (SELECT * FROM cohort_samples)`, brand)
}

// FormatResultsAt reconstructs a brand or channel report by observation time.
// The current cohort_samples winner may have superseded a measurement available
// at the cutoff. Replay metric_cohort (0010) before deduplicating channel copies.
// Historical visibility and import time are not recorded by the schema.
func (s *Store) FormatResultsAt(ctx context.Context, brand, account string, at time.Time) (FormatResults, error) {
	if strings.TrimSpace(brand) == "" || at.IsZero() {
		return FormatResults{}, errors.New("brand and observation cutoff required")
	}
	return s.formatResults(ctx, historicalSamples, brand, account, FormatTime(at))
}

const historicalSamples = `WITH eligible AS (
 SELECT p.id,p.variant_id,p.platform,p.published_at,v.brand_id,p.account_id FROM publications p JOIN variants v ON v.id=p.variant_id
 WHERE v.brand_id=?1 AND (?2='' OR p.account_id=?2)
 AND p.status='PUBLISHED' AND p.studio_visibility='public' AND p.published_at<=?3
), samples AS (
 SELECT publication_id,hours,metric_id FROM (
  SELECT s.publication_id,s.hours,s.metric_id,
   row_number() OVER(PARTITION BY s.publication_id,s.hours ORDER BY
    (s.origin='owner') DESC, CASE WHEN s.origin='owner' THEN s.metric_id END DESC,
    s.drift,s.metric_id) AS priority
  FROM possible_samples s JOIN eligible e ON e.id=s.publication_id
  WHERE s.hours IN (24,72,168) AND s.collected_at<=?3
 ) WHERE priority=1
)`

func (s *Store) formatResults(ctx context.Context, scope string, args ...any) (FormatResults, error) {
	out := FormatResults{MinSample: ab.MinSample, Ages: []FormatAge{}, NoSource: noSource}
	// Both the group statistics and the missing count must see the same snapshot.
	tx, err := s.reader.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, scope+`
 SELECT hours,platform,brand_id,genre,show_style,mascot,voice,preset,cta,hook,cuts,duration,views,retention_bp,subscribers_delta FROM (
 SELECT c.hours,p.platform,p.brand_id,k.genre,k.show_style,k.mascot,ps.voice,ps.preset,ps.cta,ps.hook,k.cuts,coalesce(ps.duration_sec,0) duration,
  m.views,m.retention_bp,m.subscribers_delta,row_number() OVER(PARTITION BY p.variant_id,p.platform,c.hours ORDER BY p.published_at,p.id) copy
 FROM samples c JOIN publication_metrics m ON m.id=c.metric_id JOIN eligible p ON p.id=c.publication_id
 JOIN publication_make k ON k.publication_id=p.id JOIN publication_snapshot ps ON ps.publication_id=p.id
 WHERE c.hours IN (24,72,168) AND m.views IS NOT NULL)
 WHERE copy=1 ORDER BY hours,platform,brand_id,genre`, args...)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	type measured struct{ views, retention, subs []float64 }
	groups := map[int]map[FormatGroup]*measured{}
	videos, watched := map[int][]ab.Video{}, map[int][]ab.Video{}
	for rows.Next() {
		var hours, cta, cuts int
		var g FormatGroup
		var show, host, voice, preset, hook string
		var sec, views float64
		var retention, subs *float64
		if err := rows.Scan(&hours, &g.Platform, &g.BrandID, &g.Genre, &show, &host, &voice, &preset, &cta, &hook, &cuts, &sec, &views, &retention, &subs); err != nil {
			return out, err
		}
		if groups[hours] == nil {
			groups[hours] = map[FormatGroup]*measured{}
		}
		set := groups[hours][g]
		if set == nil {
			set = &measured{}
			groups[hours][g] = set
		}
		set.views = append(set.views, views)
		v := ab.Video{Group: g.Platform + "|" + g.BrandID + "|" + g.Genre, Value: views, Traits: map[string]string{"show": show, "voice": voice, "host": host, "length": preset,
			"pace": paceOf(cuts, sec), "cta": fmt.Sprint(cta), "hook": hookKind(hook)}}
		videos[hours] = append(videos[hours], v)
		if retention != nil {
			set.retention = append(set.retention, *retention)
			v.Value = *retention
			watched[hours] = append(watched[hours], v)
		}
		if subs != nil {
			set.subs = append(set.subs, *subs)
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	for _, hours := range []int{24, 72, 168} {
		age := FormatAge{Hours: hours, Groups: []FormatGroup{}, Views: ab.Compare(videos[hours], FormatTraits, true), Retention: ab.Compare(watched[hours], FormatTraits, false)}
		for g, set := range groups[hours] {
			g.Videos, g.Measured = len(set.views), len(set.retention)
			g.Views, g.Retention, g.Subs = median(set.views), median(set.retention), median(set.subs)
			age.Groups = append(age.Groups, g)
		}
		slices.SortFunc(age.Groups, func(a, b FormatGroup) int {
			return strings.Compare(a.Platform+a.BrandID+a.Genre, b.Platform+b.BrandID+b.Genre)
		})
		out.Ages = append(out.Ages, age)
	}
	err = tx.QueryRowContext(ctx, scope+`
 SELECT count(*) FROM eligible p WHERE NOT EXISTS(SELECT 1 FROM publication_make WHERE publication_id=p.id)
 OR NOT EXISTS(SELECT 1 FROM samples WHERE publication_id=p.id AND hours IN (24,72,168))`, args...).Scan(&out.Skipped)
	return out, err
}

func hookKind(hook string) string {
	switch {
	case strings.TrimSpace(hook) == "":
		return ""
	case strings.HasSuffix(strings.TrimSpace(hook), "?"):
		return "question"
	}
	return "claim"
}

// paceOf is how often the picture changes.
func paceOf(cuts int, sec float64) string {
	switch each := sec / float64(max(cuts, 1)); {
	case cuts == 0 || sec <= 0:
		return ""
	case each < 3:
		return "fast"
	case each < 6:
		return "even"
	}
	return "calm"
}

func median(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	v := slices.Sorted(slices.Values(values))
	m := v[len(v)/2]
	if len(v)%2 == 0 {
		m = (m + v[len(v)/2-1]) / 2
	}
	return &m
}

// provenFormats are the differences larger than chance, at most two and only of one brand. They are hints for the
// writer: no setting, limit or experiment is started from them.
func (s *Store) provenFormats(ctx context.Context, brand string) ([]string, error) {
	all, err := s.FormatResults(ctx, brand)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, age := range all.Ages {
		for _, r := range age.Views {
			// Only what a writer decides: the host, the voice and the montage are the owner's settings.
			if r.State == ab.Better && (r.Trait == "hook" || r.Trait == "show") && len(out) < 2 {
				out = append(out, fmt.Sprintf("%s %q got more views than %q at %dh (n=%d and %d)", r.Trait, r.B.Value, r.A.Value, age.Hours, r.B.N, r.A.N))
			}
		}
	}
	return out, nil
}
