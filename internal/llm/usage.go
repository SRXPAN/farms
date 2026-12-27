package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

type (
	billingKey struct{}
	billing    struct {
		brands  []string
		variant string
	}
)

func jobID(ctx context.Context) string {
	if job, _ := ctx.Value(jobKey{}).(*jobState); job != nil {
		return job.id
	}
	return ""
}

func (c *Client) WithLedger(s *db.Store) *Client {
	c.ledger = s
	return c
}

func (c *Client) price(key string) (float64, bool) {
	raw, ok := c.cfg.LookupSecret(key)
	n, err := strconv.ParseFloat(raw, 64)
	return n, ok && err == nil && n >= 0 && n <= 100000 && !math.IsNaN(n)
}

func (c *Client) rates(model string) (float64, float64, bool) {
	name, _ := c.cfg.LookupSecret("LLM_PRICED_MODEL")
	in, ok := c.price("LLM_INPUT_USD_PER_MILLION")
	out, ok2 := c.price("LLM_OUTPUT_USD_PER_MILLION")
	return in, out, ok && ok2 && name == model
}

func (c *Client) checkBudget(ctx context.Context, ep config.LLMEndpoint) error {
	if ep.IsLocal() {
		return nil
	}
	if _, set := c.cfg.LookupSecret("LLM_MONTHLY_CAP_USD"); !set {
		return nil
	}
	limit, ok := c.price("LLM_MONTHLY_CAP_USD")
	if _, _, valid := c.rates(ep.Model); !ok || !valid || c.ledger == nil {
		return errors.New("перевірте ціну моделі й місячний ліміт LLM")
	}
	err := c.ledger.CheckBudget(ctx, c.now(), int64(math.Round(limit*1e6)))
	if err != nil && c.OnBudgetExceeded != nil {
		c.OnBudgetExceeded(ctx, err.Error())
	}
	return err
}

func (c *Client) account(ctx context.Context, ep config.LLMEndpoint, body []byte, status int, reserved int64, unsent bool) error {
	if c.ledger == nil {
		return nil
	}
	var result struct {
		Usage struct {
			Input  *int64 `json:"prompt_tokens"`
			Output *int64 `json:"completion_tokens"`
			Total  *int64 `json:"total_tokens"` // includes reasoning that some providers leave out of Output
		} `json:"usage"`
	}
	bill, _ := ctx.Value(billingKey{}).(billing)
	u := db.Usage{At: c.now(), Brands: bill.brands, Job: jobID(ctx), VariantID: bill.variant, Model: ep.Model, Local: ep.IsLocal(), Success: status >= 200 && status < 300, Reservation: reserved}
	if unsent || status >= 400 { // nothing was generated, so the reservation returns to the budget
		u.BilledTokens = new(int64)
	}
	in, out, priced := c.rates(ep.Model)
	if json.Unmarshal(body, &result) == nil {
		a, b := result.Usage.Input, result.Usage.Output
		if a != nil && b != nil && *a >= 0 && *b >= 0 && *a < 100000000 && *b < 100000000 {
			u.Input, u.Output = a, b
			used := *a + *b
			if t := result.Usage.Total; t != nil && *t > used && *t < 200000000 {
				used = *t
			}
			u.BilledTokens = &used
			if priced {
				cost := int64(math.Round(float64(*a)*in + float64(*b)*out))
				u.Micro = &cost
			}
		}
	}
	if u.Local || unsent {
		u.Micro = new(int64)
	}
	// Cancellation doesn't erase a request already sent to a provider.
	saved, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := c.ledger.RecordUsage(saved, u); err != nil {
		return fmt.Errorf("облік LLM: %w", err)
	}
	return nil
}

// cacheHit counts an answer that needed no call. A lost count never spoils the answer itself.
func (c *Client) cacheHit(ctx context.Context) {
	if c.ledger != nil {
		bill, _ := ctx.Value(billingKey{}).(billing)
		_ = c.ledger.RecordCacheHit(ctx, jobID(ctx), bill.variant, c.now())
	}
}
