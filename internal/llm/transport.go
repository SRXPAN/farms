package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"farms/internal/config"
)

// CallError describes why one endpoint call failed, so the hybrid router can decide on fallback.
type CallError struct {
	Role        string
	Status      int  // 0 for transport errors (refused, timeout, DNS)
	Provider    bool // the provider failed, as opposed to our own limits: counts for the circuit
	Unavailable bool // unreachable/overloaded: transport error, 404, 429 after retries, 5xx
	Err         error
}

func (e *CallError) Error() string {
	if e.Status > 0 {
		return fmt.Sprintf("LLM[%s] HTTP %d: %v", e.Role, e.Status, e.Err)
	}
	return fmt.Sprintf("LLM[%s]: %v", e.Role, e.Err)
}

func (e *CallError) Unwrap() error { return e.Err }

// unusableStatus marks responses meaning "this endpoint cannot serve us right now" (auth required,
// model/route missing, server error) as opposed to a bad request about the content itself.
func unusableStatus(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden ||
		status == http.StatusNotFound || status >= 500
}

// reqOptions are optional request fields; each is dropped (and the request silently retried) when
// the server rejects it with HTTP 400, so one vendor quirk never breaks a pass.
type reqOptions struct {
	jsonMode        bool // response_format={"type":"json_object"}
	presencePenalty bool // presence_penalty=0 overrides LM Studio UI sliders that break JSON
	// disableThinking sends reasoning_effort="none" (LM Studio): measured on qwen/qwen3.5-9b it cuts a
	// short JSON reply from ~49 s (thinking) to ~0.5 s. chat_template_kwargs.enable_thinking is
	// silently ignored by LM Studio, so it is not used.
	disableThinking bool
	maxTokens       int64 // cloud output ceiling, 0 sends nothing (local models)
}

func optionsFor(ep config.LLMEndpoint, maxTokens int64) reqOptions {
	return reqOptions{
		jsonMode:        ep.SupportsJSONMode(),
		presencePenalty: true,
		disableThinking: ep.Provider == config.ProviderLMStudio,
		maxTokens:       maxTokens,
	}
}

// dropRejected turns off the option the server complained about; false means nothing to drop.
func (o *reqOptions) dropRejected(body []byte) bool {
	msg := strings.ToLower(string(body))
	switch {
	case o.jsonMode && strings.Contains(msg, "response_format"):
		o.jsonMode = false
	case o.disableThinking && strings.Contains(msg, "reasoning_effort"):
		o.disableThinking = false
	case o.presencePenalty && strings.Contains(msg, "presence_penalty"):
		o.presencePenalty = false
	case o.maxTokens > 0 && strings.Contains(msg, "max_tokens"):
		o.maxTokens = 0
	default:
		return false
	}
	return true
}

func chatPayload(ep config.LLMEndpoint, task TaskClass, promptText string, images []Image, o reqOptions) ([]byte, error) {
	body := map[string]any{
		"model":       ep.Model,
		"messages":    []map[string]any{{"role": "user", "content": messageContent(promptText, images)}},
		"temperature": task.Temperature(),
	}
	if o.presencePenalty {
		body["presence_penalty"] = 0
	}
	if o.jsonMode {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	if o.disableThinking {
		body["reasoning_effort"] = "none"
	}
	if o.maxTokens > 0 {
		body["max_tokens"] = o.maxTokens
	}
	return json.Marshal(body)
}

// callEndpoint performs one chat completion against ep (no cross-endpoint fallback). keep_alive is
// never sent here: it is an Ollama-only field handled by UnloadOllama. Local endpoints take
// GPU_LOCK strictly around the HTTP round-trip and release it before any retry sleep or backoff.
//
// Cloud calls also pass the token shield (guard.go): the circuit once, a reservation per request.
func (c *Client) callEndpoint(ctx context.Context, ep config.LLMEndpoint, task TaskClass, promptText string, images []Image) (string, error) {
	limits, err := c.admit(ctx, ep)
	if err != nil {
		return "", &CallError{Role: ep.Role, Err: err}
	}
	out, err := c.request(ctx, ep, task, promptText, images, limits)
	c.answered(ctx, ep, err)
	return out, err
}

func (c *Client) request(ctx context.Context, ep config.LLMEndpoint, task TaskClass, promptText string, images []Image, limits tokenLimits) (string, error) {
	url := strings.TrimRight(ep.BaseURL, "/") + "/chat/completions"
	opts := optionsFor(ep, limits.output)
	const maxAttempts = 4
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := c.waitRateLimit(ctx, ep.Role); err != nil {
			return "", err
		}
		payload, err := chatPayload(ep, task, promptText, images, opts)
		if err != nil {
			return "", err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		live, err := c.cfg.LiveLLM(ep)
		if err != nil {
			return "", err
		}
		if ep = live; ep.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+ep.APIKey)
		}

		if err := c.checkBudget(ctx, ep); err != nil {
			return "", &CallError{Role: ep.Role, Err: err}
		}
		release, err := c.acquireGPUIfLocal(ctx, ep)
		if err != nil {
			return "", err
		}
		reserved, err := c.reserve(ctx, ep, limits, promptText, len(images))
		if err != nil {
			release()
			return "", &CallError{Role: ep.Role, Err: err}
		}
		resp, doErr := c.httpClient.Do(req)
		var body []byte
		var readErr error
		status := 0
		var retryAfter string
		if doErr == nil {
			status = resp.StatusCode
			retryAfter = resp.Header.Get("Retry-After")
			body, readErr = io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			_ = resp.Body.Close()
		}
		release()

		if doErr != nil {
			if err := c.account(ctx, ep, nil, 0, reserved, neverSent(doErr)); err != nil {
				return "", err
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if ep.IsLocal() || attempt == maxAttempts-1 {
				return "", &CallError{Role: ep.Role, Provider: true, Unavailable: true, Err: errors.New(c.redactor.Redact(doErr.Error()))}
			}
			if sErr := c.sleep(ctx, time.Duration(1<<attempt)*time.Second); sErr != nil {
				return "", sErr
			}
			continue
		}
		if err := c.account(ctx, ep, body, status, reserved, false); err != nil {
			return "", err
		}
		if readErr != nil {
			return "", &CallError{Role: ep.Role, Provider: true, Unavailable: true, Err: readErr}
		}

		switch {
		case status == http.StatusTooManyRequests || status == http.StatusServiceUnavailable || status == http.StatusBadGateway:
			c.extendRateLimit(ep.Role, parseRetryAfter(retryAfter, c.now(), attempt))
			if attempt == maxAttempts-1 {
				return "", &CallError{Role: ep.Role, Status: status, Provider: true, Unavailable: true,
					Err: fmt.Errorf("після %d спроб: %s", maxAttempts, c.redactor.Redact(string(body)))}
			}
			continue
		case status == http.StatusBadRequest && opts.dropRejected(body):
			attempt-- // dropping an optional field is not a failed attempt (at most 4 fields)
			continue
		case status >= 400:
			return "", &CallError{Role: ep.Role, Status: status, Provider: true, Unavailable: unusableStatus(status),
				Err: errors.New(c.redactor.Redact(string(body)))}
		}

		var out struct {
			Choices []struct {
				Finish  string `json:"finish_reason"`
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			return "", &CallError{Role: ep.Role, Provider: true, Err: fmt.Errorf("некоректна відповідь LLM API: %w", err)}
		}
		if len(out.Choices) == 0 {
			return "", &CallError{Role: ep.Role, Provider: true, Err: errors.New("порожній масив choices у відповіді LLM")}
		}
		if out.Choices[0].Finish == "length" { // a truncated answer cannot be corrected by asking again
			return "", &CallError{Role: ep.Role, Provider: true, Err: errors.New("відповідь обрізано на LLM_MAX_OUTPUT_TOKENS")}
		}
		return out.Choices[0].Message.Content, nil
	}
	return "", &CallError{Role: ep.Role, Provider: true, Unavailable: true, Err: errors.New("перевищено ліміт спроб запиту до LLM")}
}
