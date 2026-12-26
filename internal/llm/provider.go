package llm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"farms/internal/config"
)

// GPUAcquirer acquires the exclusive GPU_LOCK and returns its release function.
type GPUAcquirer func(ctx context.Context) (func(), error)

// WithGPULock makes completions to a LOCAL model (LM Studio / Ollama / any loopback endpoint) hold
// GPU_LOCK, because they share VRAM with ML adapters. Cloud endpoints (Gemini, remote OpenAI-
// compatible URLs) never take the lock, so a slow API call cannot block GPU work.
func (c *Client) WithGPULock(acquire GPUAcquirer) *Client {
	c.gpuAcquire = acquire
	return c
}

func (c *Client) acquireGPUIfLocal(ctx context.Context, ep config.LLMEndpoint) (func(), error) {
	if c.gpuAcquire == nil || !ep.IsLocal() {
		return func() {}, nil
	}
	return c.gpuAcquire(ctx)
}

// TestResult is the outcome of a live LLM round-trip used by the Workbench test buttons.
type TestResult struct {
	Role      string `json:"role"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	BaseURL   string `json:"base_url"`
	Local     bool   `json:"local"`
	LatencyMs int64  `json:"latency_ms"`
	Reply     string `json:"reply"`
}

// TestCompletion sends a tiny JSON prompt to one endpoint ("" / "primary" / "cloud" or "local")
// without fallback, so each side of a hybrid setup can be verified on its own.
func (c *Client) TestCompletion(ctx context.Context, target string) (TestResult, error) {
	ep := c.primary
	if target == config.RoleLocal {
		if c.local == nil {
			return TestResult{Role: config.RoleLocal}, errors.New("локальна LLM не налаштована (потрібно LLM_ROUTING_MODE=hybrid і LOCAL_LLM_*)")
		}
		ep = *c.local
	}
	res := TestResult{Role: ep.Role, Provider: ep.Provider, Model: ep.Model, BaseURL: ep.BaseURL, Local: ep.IsLocal()}
	start := time.Now()
	// The owner's test is allowed during a pause, and a good answer ends it.
	ctx = withJob(context.WithValue(ctx, manualKey{}, true), "test")
	raw, err := c.callEndpoint(ctx, ep, TaskStrict, `Reply with ONLY this JSON object and nothing else: {"ok": true}`, nil)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		return res, err
	}
	res.Reply = strings.TrimSpace(raw)
	var parsed struct {
		OK bool `json:"ok"`
	}
	if jErr := json.Unmarshal([]byte(cleanModelJSON(raw)), &parsed); jErr != nil || !parsed.OK {
		return res, errors.New("модель відповіла, але не повернула очікуваний JSON {\"ok\": true}")
	}
	c.jobFinished(ctx, true)
	return res, nil
}
