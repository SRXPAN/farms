package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/events"
	"farms/internal/sanity"
)

// GenerateRequest configures a strict prompt-driven JSON completion with optional disk cache.
// Prompt.ID also selects the task class (see TaskClassOf) and therefore the hybrid route.
type GenerateRequest struct {
	Brands []string
	// VariantID books the cost on an existing video. Job receives the key of the calls when the video
	// does not exist yet; pass it to Store.LinkUsage after creation.
	VariantID string
	Job       *string
	// ModelUsed receives the successful endpoint model, including fallback. Cache hits make no call.
	ModelUsed          *string
	SourceID           string
	Prompt             LoadedPrompt
	Vars               map[string]string
	MaxSelfCorrections int
	// Images turn the request into a Vision task: cloud endpoint only, never a text-only fallback.
	Images []Image
}

// Client handles rate-limit-aware JSON requests to Gemini / LM Studio / OpenAI / Ollama
// (OpenAI-compatible API), hybrid cloud+local routing with fallback, Ollama VRAM unloading,
// and self-correction retries.
type Client struct {
	ledger           *db.Store
	OnFallback       func(context.Context, string)
	OnBudgetExceeded func(context.Context, string)
	cfg              config.Config
	primary          config.LLMEndpoint
	local            *config.LLMEndpoint // set only in LLM_ROUTING_MODE=hybrid
	httpClient       *http.Client
	cache            *Cache
	redactor         *events.Redactor
	logger           *slog.Logger
	now              func() time.Time
	sleep            func(ctx context.Context, d time.Duration) error
	gpuAcquire       GPUAcquirer

	mu             sync.Mutex
	rateLimitUntil map[string]time.Time // per endpoint role: a cloud 429 never throttles the local model
}

// NewClient constructs an LLM client from validated Config.
func NewClient(cfg config.Config, cache *Cache, redactor *events.Redactor) *Client {
	if redactor == nil {
		redactor = events.NewRedactor(cfg.SecretValues()...)
	}
	c := &Client{
		cfg:     cfg,
		primary: cfg.PrimaryLLM(),
		httpClient: &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 || req.URL.Host != via[0].URL.Host || req.URL.Scheme != via[0].URL.Scheme {
				return http.ErrUseLastResponse
			}
			return nil
		}},
		cache:          cache,
		redactor:       redactor,
		now:            time.Now,
		sleep:          sleepWithContext,
		rateLimitUntil: make(map[string]time.Time),
	}
	if local, ok := cfg.LocalLLM(); ok {
		c.local = &local
	}
	return c
}

// UnloadOllama sends keep_alive=0 to free VRAM before launching GPU ML/render adapters (Ollama only).
func (c *Client) UnloadOllama(ctx context.Context) error {
	if c.cfg.LLMProvider != config.ProviderOllama {
		return nil
	}
	base := strings.TrimRight(c.cfg.LLMBaseURL, "/")
	base = strings.TrimSuffix(base, "/v1")
	if base == "" {
		return errors.New("некоректний LLM_BASE_URL для Ollama")
	}

	body, _ := json.Marshal(map[string]any{
		"model":      c.cfg.LLMModel,
		"prompt":     "",
		"stream":     false,
		"keep_alive": 0,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("ollama keep_alive=0: %s", c.redactor.Redact(err.Error()))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("ollama keep_alive=0 HTTP %d", resp.StatusCode)
	}
	return nil
}

// CompleteJSON renders the prompt, checks Sanity-validated disk cache, calls the routed LLM with
// 429/backoff and hybrid fallback, cleans <think> blocks and fences, runs up to MaxSelfCorrections
// retries on validation failure, and caches only after passing Sanity Gate.
func CompleteJSON[T any](
	ctx context.Context,
	c *Client,
	req GenerateRequest,
	validate func(T) (T, error),
) (T, bool, error) {
	var zero T
	ctx = context.WithValue(ctx, billingKey{}, billing{req.Brands, req.VariantID})
	baseVars := maps.Clone(req.Vars)
	if baseVars == nil {
		baseVars = map[string]string{}
	}
	if _, hasFB := baseVars["correction_feedback"]; !hasFB {
		baseVars["correction_feedback"] = ""
	}
	baseRendered, err := req.Prompt.Render(baseVars)
	if err != nil {
		return zero, false, err
	}

	task := TaskClassOf(req.Prompt.ID)
	if len(req.Images) > 0 {
		task = TaskVision
	}
	firstEp, _ := c.route(ctx, task)
	cacheKey := CacheKey(req.Prompt, firstEp.Model+"\n"+baseRendered+imagesDigest(req.Images))
	// Repeating the same prompt, also after a restart, spends the same daily job budget.
	ctx = withJob(ctx, req.SourceID+"/"+cacheKey)
	if req.Job != nil {
		*req.Job = jobID(ctx)
	}
	if req.SourceID != "" && c.cache != nil {
		if raw, ok := c.cache.LoadLLM(req.SourceID, cacheKey); ok {
			var cached T
			if json.Unmarshal(raw, &cached) == nil {
				if validate == nil {
					c.cacheHit(ctx)
					return cached, true, nil
				}
				if validCached, vErr := validate(cached); vErr == nil {
					c.cacheHit(ctx)
					return validCached, true, nil
				}
			}
		}
	}

	maxCorrections := req.MaxSelfCorrections
	if maxCorrections <= 0 {
		maxCorrections = 2
	}

	vars := maps.Clone(baseVars)
	var lastErr error
	for attempt := 0; attempt <= maxCorrections; attempt++ {
		rendered, rErr := req.Prompt.Render(vars)
		if rErr != nil {
			return zero, false, rErr
		}
		if err := takeAttempt(ctx); err != nil {
			if lastErr != nil {
				err = fmt.Errorf("%w: %v", err, lastErr)
			}
			return zero, false, err
		}
		rawContent, model, httpErr := c.complete(ctx, req.Prompt.ID, rendered, req.Images)
		if httpErr != nil {
			return zero, false, httpErr
		}

		if req.ModelUsed != nil {
			*req.ModelUsed = model
		}
		var parsed T
		if uErr := json.Unmarshal([]byte(cleanModelJSON(rawContent)), &parsed); uErr != nil {
			lastErr = fmt.Errorf("%w: некоректний JSON від LLM (%v)", sanity.ErrContentRejected, uErr)
			vars["correction_feedback"] = fmt.Sprintf("Previous output rejected (%s). Fix all issues and return ONLY valid JSON.", lastErr.Error())
			continue
		}
		if validate != nil {
			sanitized, vErr := validate(parsed)
			if vErr != nil {
				lastErr = vErr
				vars["correction_feedback"] = fmt.Sprintf("Previous output rejected (%s). Fix all issues and return ONLY valid JSON.", vErr.Error())
				continue
			}
			parsed = sanitized
		}

		if req.SourceID != "" && c.cache != nil {
			if outBytes, mErr := json.Marshal(parsed); mErr == nil {
				if sErr := c.cache.SaveLLM(req.SourceID, cacheKey, outBytes); sErr != nil {
					return zero, false, sErr
				}
			}
		}
		c.jobFinished(ctx, true)
		return parsed, false, nil
	}

	c.jobFinished(ctx, false)
	if lastErr != nil {
		return zero, false, fmt.Errorf("%w: %v", sanity.ErrContentRejected, lastErr)
	}
	return zero, false, sanity.ErrContentRejected
}

func (c *Client) waitRateLimit(ctx context.Context, role string) error {
	c.mu.Lock()
	until := c.rateLimitUntil[role]
	c.mu.Unlock()
	if wait := until.Sub(c.now()); wait > 0 {
		return c.sleep(ctx, wait)
	}
	return nil
}

func (c *Client) extendRateLimit(role string, delay time.Duration) {
	if delay <= 0 {
		return
	}
	target := c.now().Add(delay)
	c.mu.Lock()
	if target.After(c.rateLimitUntil[role]) {
		c.rateLimitUntil[role] = target
	}
	c.mu.Unlock()
}

func parseRetryAfter(header string, now time.Time, attempt int) time.Duration {
	if secs, err := strconv.Atoi(strings.TrimSpace(header)); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(strings.TrimSpace(header)); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return min(time.Duration(2<<attempt)*time.Second, 60*time.Second)
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
