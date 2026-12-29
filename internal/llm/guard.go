package llm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"strconv"
	"sync"
	"time"

	"farms/internal/config"
	"farms/internal/db"
)

// The token shield protects paid endpoints only. State lives in SQLite, so the UI, the CLI and a
// restarted process share one budget and one circuit.
const (
	defaultDailyTokens  = 500000
	defaultVideoTokens  = 96000
	defaultOutputTokens = 8192
	defaultBreaker      = 4
	imageTokens         = 2600 // upper estimate for one contact sheet
)

// TrialTokens is the most one trial of the owner can use: a question of two lines and the longest answer allowed for it.
const (
	trialOutput = 2048
	TrialTokens = trialOutput + 128
)

type (
	jobKey    struct{}
	manualKey struct{}
)

// jobState follows one CompleteJSON: its budget key, the circuits it already passed (a half-open
// circuit admits one job, not one request) and the endpoint that answered.
type jobState struct {
	id     string
	mu     sync.Mutex
	passed map[string]bool
	last   string // cloud endpoint of the latest answer, empty after a failure or a local answer
}

func withJob(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, jobKey{}, &jobState{id: hashKey(id), passed: map[string]bool{}})
}

func hashKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:32]
}

func endpointKey(ep config.LLMEndpoint) string {
	return hashKey(ep.Provider + "\n" + ep.BaseURL + "\n" + ep.Model)
}

type tokenLimits struct{ daily, video, output, breaker int64 }

func (c *Client) tokenLimits() (tokenLimits, error) {
	l := tokenLimits{defaultDailyTokens, defaultVideoTokens, defaultOutputTokens, defaultBreaker}
	for _, f := range []struct {
		key string
		to  *int64
		min int64
	}{{"LLM_DAILY_TOKEN_LIMIT", &l.daily, 0}, {"LLM_VIDEO_TOKEN_LIMIT", &l.video, 0},
		{"LLM_MAX_OUTPUT_TOKENS", &l.output, 256}, {"LLM_BREAKER_FAILURES", &l.breaker, 1}} {
		raw, ok := c.cfg.LookupSecret(f.key)
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < f.min {
			return l, fmt.Errorf("перевірте %s у налаштуваннях", f.key)
		}
		*f.to = n
	}
	return l, nil
}

// admit checks the circuit before the first request of a job to ep. Local models are free.
func (c *Client) admit(ctx context.Context, ep config.LLMEndpoint) (tokenLimits, error) {
	if ep.IsLocal() {
		return tokenLimits{}, nil
	}
	l, err := c.tokenLimits()
	if err != nil {
		return l, err
	}
	manual, _ := ctx.Value(manualKey{}).(bool)
	if manual {
		l.output = min(l.output, trialOutput)
	}
	if c.ledger == nil {
		return l, nil
	}
	key := endpointKey(ep)
	if job, _ := ctx.Value(jobKey{}).(*jobState); job != nil {
		job.mu.Lock()
		defer job.mu.Unlock()
		if job.passed[key] {
			return l, nil
		}
		job.passed[key] = true
	}
	if manual {
		return l, nil
	}
	if err := c.ledger.CheckCircuit(ctx, key, c.now()); err != nil {
		c.shieldStop(ctx, ep, err)
		return l, err
	}
	return l, nil
}

// reserve books the worst case of one request before it is sent. account settles it.
func (c *Client) reserve(ctx context.Context, ep config.LLMEndpoint, l tokenLimits, prompt string, images int) (int64, error) {
	if ep.IsLocal() || c.ledger == nil {
		return 0, nil
	}
	job := hashKey(prompt)
	if j, _ := ctx.Value(jobKey{}).(*jobState); j != nil {
		job = j.id
	}
	asked := estimateTokens(prompt) + int64(images)*imageTokens
	var money []db.MoneyCap
	if limit, ok := c.price("LLM_MONTHLY_CAP_USD"); ok { // checkBudget has made sure that the prices are known
		in, out, _ := c.rates(ep.Model)
		money = append(money, db.MoneyCap{Micro: int64(math.Round(limit * 1e6)), Input: in, Output: out, Prompt: asked})
	}
	id, err := c.ledger.ReserveTokens(ctx, c.now(), job, asked+l.output, l.daily, l.video, money...)
	if err != nil {
		c.shieldStop(ctx, ep, err)
	}
	return id, err
}

// estimateTokens rounds up: about 3 Latin or 2 other characters per token.
func estimateTokens(s string) int64 {
	var sixths int64
	for _, r := range s {
		if r < 128 {
			sixths += 2
		} else {
			sixths += 3
		}
	}
	return sixths/6 + 64
}

// answered remembers who produced the text. A failed endpoint gets one failure on record, however
// many HTTP attempts it took. Our own limits and a canceled pass are not provider failures.
func (c *Client) answered(ctx context.Context, ep config.LLMEndpoint, err error) {
	last := ""
	if err == nil && !ep.IsLocal() {
		last = endpointKey(ep)
	}
	if job, _ := ctx.Value(jobKey{}).(*jobState); job != nil {
		job.mu.Lock()
		job.last = last
		job.mu.Unlock()
	}
	var ce *CallError
	if errors.As(err, &ce) && ce.Provider && !ep.IsLocal() && c.ledger != nil && ctx.Err() == nil {
		c.circuitResult(ctx, endpointKey(ep), false)
	}
}

// jobFinished closes the circuit after a validated answer. A job that used up its corrections on
// invalid output counts as one failure, because repeating it only burns tokens.
func (c *Client) jobFinished(ctx context.Context, ok bool) {
	job, _ := ctx.Value(jobKey{}).(*jobState)
	if job == nil || c.ledger == nil {
		return
	}
	job.mu.Lock()
	key := job.last
	job.mu.Unlock()
	if key != "" {
		c.circuitResult(ctx, key, ok)
	}
}

func (c *Client) circuitResult(ctx context.Context, key string, ok bool) {
	l, err := c.tokenLimits()
	if err != nil {
		return
	}
	saved, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	blocked, err := c.ledger.CircuitResult(saved, key, ok, int(l.breaker), c.now())
	if err != nil {
		c.log().Error("LLM: не збережено стан запобіжника", "err", err)
	} else if blocked {
		c.log().Warn("LLM: запобіжник спрацював, пауза 15 хв", "failures", l.breaker)
	}
}

// shieldStop leaves one clear line in the journal and alerts the owner.
func (c *Client) shieldStop(ctx context.Context, ep config.LLMEndpoint, err error) {
	c.log().Warn("LLM: платний запит зупинено", "model", ep.Model, "reason", err.Error())
	if c.OnBudgetExceeded != nil && (errors.Is(err, db.ErrDailyTokens) || errors.Is(err, db.ErrVideoTokens) || errors.Is(err, db.ErrMonthlyCap)) {
		c.OnBudgetExceeded(ctx, err.Error())
	}
}

func (c *Client) log() *slog.Logger {
	if c.logger != nil {
		return c.logger
	}
	return slog.Default()
}

// neverSent reports a failure to connect. After a timeout the provider may still bill the request.
func neverSent(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "dial"
}

// ResetCircuit lets the next request through at once: the owner has just connected the model with a checked key, so the
// failures of the previous one say nothing.
func ResetCircuit(ctx context.Context, store *db.Store, cfg config.Config, now time.Time) error {
	_, err := store.CircuitResult(ctx, endpointKey(cfg.PrimaryLLM()), true, 1, now)
	return err
}
