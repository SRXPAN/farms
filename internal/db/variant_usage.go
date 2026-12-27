package db

import (
	"context"
	"database/sql"
	"fmt"
)

// VideoUsage is what the LLM calls of one video cost. Work shared by several videos (Vision tags of
// the footage, choosing the clips of a donor) is not included.
type VideoUsage struct {
	Calls     int    `json:"calls"`
	Local     int    `json:"local"`
	Unpriced  int    `json:"unpriced"`
	CostMicro *int64 `json:"cost_micro"` // null while any call has no price or no call is known
	Tokens    *int64 `json:"tokens"`     // null while any answered call has not told its tokens
	CacheHits int    `json:"cache_hits"` // answers that needed no call
	known     int64
}

// LinkUsage gives a new video the calls that wrote its script, including rejected attempts of the
// same job. A call belongs to one video only, so nothing is counted twice.
func (s *Store) LinkUsage(ctx context.Context, job, variantID string) error {
	if job == "" || variantID == "" {
		return nil
	}
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		for _, table := range []string{"llm_usage", "llm_cache_hits"} {
			if _, err := c.ExecContext(ctx, "UPDATE "+table+" SET variant_id=? WHERE job=? AND job<>'' AND variant_id IS NULL", variantID, job); err != nil {
				return err
			}
		}
		return nil
	})
}

// VideoUsage sums the calls linked to a video. Channel and brand totals keep using usage_share.
func (s *Store) VideoUsage(ctx context.Context, variantID string) (VideoUsage, error) {
	var u VideoUsage
	var tokens int64
	var silent int
	err := s.reader.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(local),0),
 count(*) FILTER(WHERE cost_micro IS NULL), coalesce(sum(cost_micro),0), coalesce(sum(input_tokens+output_tokens),0),
 count(*) FILTER(WHERE success=1 AND (input_tokens IS NULL OR output_tokens IS NULL)),
 (SELECT count(*) FROM llm_cache_hits WHERE variant_id=?1) FROM llm_usage WHERE variant_id=?1`, variantID).
		Scan(&u.Calls, &u.Local, &u.Unpriced, &u.known, &tokens, &silent, &u.CacheHits)
	if err == nil && u.Calls > 0 && u.Unpriced == 0 {
		u.CostMicro = &u.known
	}
	if err == nil && u.Calls > 0 && silent == 0 {
		u.Tokens = &tokens
	}
	return u, err
}

func (u VideoUsage) String() string {
	switch {
	case u.Calls == 0:
		return "невідома: для цього ролика немає записаних викликів LLM"
	case u.Unpriced == u.Calls:
		return fmt.Sprintf("невідома: викликів %d, ціну не визначено", u.Calls)
	case u.Unpriced > 0:
		return fmt.Sprintf("щонайменше %d micro-USD: викликів %d, без ціни %d", u.known, u.Calls, u.Unpriced)
	case u.Local == u.Calls:
		return fmt.Sprintf("0 micro-USD: локальна модель, викликів %d", u.Calls)
	}
	return fmt.Sprintf("%d micro-USD: викликів %d", u.known, u.Calls)
}
