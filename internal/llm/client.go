package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"farms/internal/config"
	"farms/internal/events"
	"farms/internal/sanity"
)

// GenerateRequest configures a strict prompt-driven JSON completion with optional disk cache.
type GenerateRequest struct {
	SourceID           string
	Prompt             LoadedPrompt
	Vars               map[string]string
	MaxSelfCorrections int
}

// Client handles rate-limit-aware OpenAI/Ollama JSON requests, VRAM unloading, and self-correction retries.
type Client struct {
	cfg        config.Config
	httpClient *http.Client
	cache      *Cache
	redactor   *events.Redactor
	now        func() time.Time
	sleep      func(ctx context.Context, d time.Duration) error

	mu             sync.Mutex
	rateLimitUntil time.Time
}

// NewClient constructs an LLM client from validated Config.
func NewClient(cfg config.Config, cache *Cache, redactor *events.Redactor) *Client {
	if redactor == nil {
		redactor = events.NewRedactor(cfg.SecretValues()...)
	}
	return &Client{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 90 * time.Second},
		cache:      cache,
		redactor:   redactor,
		now:        time.Now,
		sleep:      sleepWithContext,
	}
}

// UnloadOllama sends keep_alive=0 to free 12GB VRAM before launching GPU ML/render adapters.
func (c *Client) UnloadOllama(ctx context.Context) error {
	if c.cfg.LLMProvider != "ollama" {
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

// CompleteJSON renders the prompt, checks Sanity-validated disk cache, calls the LLM with 429/backoff,
// runs up to MaxSelfCorrections retries on validation failure, and caches only after passing Sanity Gate.
func CompleteJSON[T any](
	ctx context.Context,
	c *Client,
	req GenerateRequest,
	validate func(T) (T, error),
) (T, bool, error) {
	var zero T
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

	cacheKey := CacheKey(req.Prompt, baseRendered)
	if req.SourceID != "" && c.cache != nil {
		if raw, ok := c.cache.LoadLLM(req.SourceID, cacheKey); ok {
			var cached T
			if json.Unmarshal(raw, &cached) == nil {
				if validate == nil {
					return cached, true, nil
				}
				if validCached, vErr := validate(cached); vErr == nil {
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
		rawContent, httpErr := c.postChatCompletion(ctx, rendered)
		if httpErr != nil {
			return zero, false, httpErr
		}

		var parsed T
		if uErr := json.Unmarshal([]byte(stripJSONFence(rawContent)), &parsed); uErr != nil {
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
		return parsed, false, nil
	}

	if lastErr != nil {
		return zero, false, fmt.Errorf("%w: %v", sanity.ErrContentRejected, lastErr)
	}
	return zero, false, sanity.ErrContentRejected
}

func (c *Client) postChatCompletion(ctx context.Context, promptText string) (string, error) {
	endpoint := strings.TrimRight(c.cfg.LLMBaseURL, "/") + "/chat/completions"
	payloadBytes, err := json.Marshal(map[string]any{
		"model": c.cfg.LLMModel,
		"messages": []map[string]string{
			{"role": "user", "content": promptText},
		},
		"response_format": map[string]string{"type": "json_object"},
		"temperature":     0.3,
	})
	if err != nil {
		return "", err
	}

	const maxAttempts = 4
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := c.waitRateLimit(ctx); err != nil {
			return "", err
		}
		req, rErr := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payloadBytes))
		if rErr != nil {
			return "", rErr
		}
		req.Header.Set("Content-Type", "application/json")
		if c.cfg.LLMAPIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.cfg.LLMAPIKey)
		}

		resp, doErr := c.httpClient.Do(req)
		if doErr != nil {
			if attempt == maxAttempts-1 {
				return "", fmt.Errorf("помилка запиту LLM: %s", c.redactor.Redact(doErr.Error()))
			}
			if sErr := c.sleep(ctx, time.Duration(1<<attempt)*time.Second); sErr != nil {
				return "", sErr
			}
			continue
		}

		bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return "", readErr
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusBadGateway {
			delay := parseRetryAfter(resp.Header.Get("Retry-After"), c.now(), attempt)
			c.extendRateLimit(delay)
			if attempt == maxAttempts-1 {
				return "", fmt.Errorf("LLM HTTP %d після %d спроб: %s", resp.StatusCode, maxAttempts, c.redactor.Redact(string(bodyBytes)))
			}
			continue
		}
		if resp.StatusCode >= 400 {
			return "", fmt.Errorf("LLM HTTP %d: %s", resp.StatusCode, c.redactor.Redact(string(bodyBytes)))
		}

		var out struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(bodyBytes, &out); err != nil {
			return "", fmt.Errorf("некоректна відповідь LLM API: %w", err)
		}
		if len(out.Choices) == 0 {
			return "", errors.New("порожній масив choices у відповіді LLM")
		}
		return out.Choices[0].Message.Content, nil
	}
	return "", errors.New("перевищено ліміт спроб запиту до LLM")
}

func (c *Client) waitRateLimit(ctx context.Context) error {
	c.mu.Lock()
	until := c.rateLimitUntil
	c.mu.Unlock()
	if wait := until.Sub(c.now()); wait > 0 {
		return c.sleep(ctx, wait)
	}
	return nil
}

func (c *Client) extendRateLimit(delay time.Duration) {
	if delay <= 0 {
		return
	}
	target := c.now().Add(delay)
	c.mu.Lock()
	if target.After(c.rateLimitUntil) {
		c.rateLimitUntil = target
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

func stripJSONFence(raw string) string {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		if idx := strings.IndexByte(s, '\n'); idx >= 0 {
			s = s[idx+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	return strings.TrimSpace(s)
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
