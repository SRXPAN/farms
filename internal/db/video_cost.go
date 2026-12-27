package db

import (
	"context"
	"fmt"
	"time"
)

// AcceptedCost is what the videos of one month cost together with everything that did not work out. An unknown price
// stays unknown: it is never counted as zero.
type AcceptedCost struct {
	Month      string  `json:"month"`
	Videos     int     `json:"videos"`
	Accepted   int     `json:"accepted"`
	Failed     int     `json:"failed"`
	Seconds    float64 `json:"accepted_sec"`
	Repairs    int     `json:"repairs"`
	Calls      int     `json:"calls"`
	Local      int     `json:"local"`
	Refused    int     `json:"refused_calls"` // answered with an error
	CacheHits  int     `json:"cache_hits"`
	Unpriced   int     `json:"unpriced"`
	Tokens     *int64  `json:"tokens"`       // nil while any call has not told its tokens
	TotalMicro *int64  `json:"total_micro"`  // nil while any call has no price
	PerMicro   *int64  `json:"per_accepted"` // nil without an accepted video or with an unknown price
}

// AcceptedCost counts the calls of the month, also the ones that belong to no finished video, and the videos started
// in it. Accepted means approved by a person or by the rules the owner has allowed.
func (s *Store) AcceptedCost(ctx context.Context, month string) (AcceptedCost, error) {
	out := AcceptedCost{Month: month}
	at, err := time.Parse("2006-01", month)
	if err != nil || !validMonth(month) {
		return out, fmt.Errorf("invalid report month")
	}
	start, end := monthBounds(at)
	var tokens, total int64
	var silent int
	err = s.reader.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(local),0),count(*) FILTER(WHERE success=0),count(*) FILTER(WHERE cost_micro IS NULL),
 coalesce(sum(cost_micro),0),coalesce(sum(input_tokens+output_tokens),0),count(*) FILTER(WHERE success=1 AND (input_tokens IS NULL OR output_tokens IS NULL)),
 (SELECT count(*) FROM llm_cache_hits WHERE at>=?1 AND at<?2) FROM llm_usage WHERE at>=?1 AND at<?2`, start, end).
		Scan(&out.Calls, &out.Local, &out.Refused, &out.Unpriced, &total, &tokens, &silent, &out.CacheHits)
	if err != nil {
		return out, err
	}
	err = s.reader.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE status='READY'),count(*) FILTER(WHERE status IN ('FAILED','QUARANTINE')),
 coalesce(sum(duration_sec) FILTER(WHERE status='READY'),0),
 coalesce(sum(CASE WHEN json_valid(render_manifest) THEN json_array_length(render_manifest,'$.qc_repairs') END),0)
 FROM variants WHERE created_at>=? AND created_at<?`, start, end).Scan(&out.Videos, &out.Accepted, &out.Failed, &out.Seconds, &out.Repairs)
	if err != nil {
		return out, err
	}
	if silent == 0 {
		out.Tokens = &tokens
	}
	if out.Unpriced == 0 {
		out.TotalMicro = &total
		if out.Accepted > 0 {
			per := total / int64(out.Accepted)
			out.PerMicro = &per
		}
	}
	return out, nil
}

// RecordCacheHit notes an answer that needed no call. The video is known at once or when its script is linked.
func (s *Store) RecordCacheHit(ctx context.Context, job, variantID string, at time.Time) error {
	return s.growthUpdate(ctx, `INSERT INTO llm_cache_hits(at,job,variant_id) VALUES(?,?,nullif(?,''))`, FormatTime(at), job, variantID)
}
