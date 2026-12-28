package llm

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"farms/internal/config"
)

// TaskClass selects sampling parameters and, in hybrid mode, the endpoint.
type TaskClass string

const (
	// TaskStrict: structured extraction that must be precise (extract_clips; later storyboard,
	// Vision). Cloud model in hybrid mode, temperature 0.3.
	TaskStrict TaskClass = "strict"
	// TaskRoutine: short routine copy (caption; later rewrites, comment replies). Local LM Studio
	// in hybrid mode, temperature 0.5.
	TaskRoutine TaskClass = "routine"
	// TaskVision: any prompt with images (contact-sheet tagging). Cloud endpoint only — a text-only
	// local model can't see images, so Vision never falls back. Temperature 0.3.
	TaskVision TaskClass = "vision"
)

// Temperature is sent explicitly so LM Studio UI defaults can never change JSON behaviour.
func (t TaskClass) Temperature() float64 {
	if t == TaskRoutine {
		return 0.5
	}
	return 0.3
}

// routinePrompts lists prompt IDs handled as routine copy. Any prompt not listed is strict, so a
// new prompt goes to the stronger (cloud) model until it is consciously classified here.
var routinePrompts = map[string]bool{
	"caption": true,
}

// TaskClassOf maps a config/prompts/<id>.md prompt ID to its task class.
func TaskClassOf(promptID string) TaskClass {
	if routinePrompts[promptID] {
		return TaskRoutine
	}
	return TaskStrict
}

// WithLogger sets the logger used for hybrid fallback warnings.
func (c *Client) WithLogger(l *slog.Logger) *Client {
	c.logger = l
	return c
}

type routeKey struct{}

// WithRoute pins the endpoint of the calls made with ctx, as a brand chose in the Node Studio:
// "local" tries LM Studio first and the cloud only with the owner's permission, "cloud" never uses the local model.
// OnlyLocal never leaves this computer, see HasLocal. Any other value keeps the configured routing.
// Vision always stays in the cloud.
func WithRoute(ctx context.Context, engine string) context.Context {
	return context.WithValue(ctx, routeKey{}, engine)
}

// OnlyLocal is the route of work that must cost nothing.
const OnlyLocal = "only_local"

// ErrNoPaidFallback stops a task whose local model is silent: only the owner may move it to the paid one.
var ErrNoPaidFallback = errors.New("перехід на платну модель не дозволено")

// paidFallback asks for the permission again before every such request: it may be given or taken back while work runs.
func (c *Client) paidFallback() bool {
	now, err := c.cfg.Live()
	return err == nil && now.PaidFallback()
}

// HasLocal reports whether a model of this computer is configured.
func (c *Client) HasLocal() bool { return c.local != nil || c.primary.IsLocal() }

// route returns the endpoint to try first and the fallback (nil in single mode).
// Hybrid: routine -> local first, then the cloud when the owner allows it; strict -> cloud first, local fallback.
func (c *Client) route(ctx context.Context, task TaskClass) (config.LLMEndpoint, *config.LLMEndpoint) {
	if c.local == nil || task == TaskVision {
		return c.primary, nil
	}
	primary, local := c.primary, *c.local
	switch pin, _ := ctx.Value(routeKey{}).(string); pin {
	case "local":
		return local, &primary
	case OnlyLocal:
		return local, nil
	case "cloud":
		return primary, nil
	}
	if task == TaskRoutine {
		return local, &primary
	}
	return primary, &local
}

// shouldFallback: local -> cloud only when the local server is unreachable (connection refused,
// timeout, 404 model/endpoint, 5xx); cloud -> local on any cloud failure (429 after retries, 5xx,
// auth, network). Context cancellation never falls back.
func shouldFallback(from config.LLMEndpoint, err error) bool {
	var ce *CallError
	if !errors.As(err, &ce) {
		return false
	}
	if from.IsLocal() {
		return ce.Unavailable
	}
	return true
}

// complete sends a rendered prompt through the routed endpoint, falling back once in hybrid mode
// (never for Vision prompts, which carry images).
func (c *Client) complete(ctx context.Context, promptID, prompt string, images []Image) (string, string, error) {
	task := TaskClassOf(promptID)
	if len(images) > 0 {
		task = TaskVision
	}
	first, second := c.route(ctx, task)
	out, err := c.callEndpoint(ctx, first, task, prompt, images)
	if err == nil || second == nil || !shouldFallback(first, err) {
		return out, first.Model, err
	}
	if first.IsLocal() && !second.IsLocal() && !c.paidFallback() {
		return "", first.Model, fmt.Errorf("%w; %w", err, ErrNoPaidFallback)
	}
	if c.OnFallback != nil {
		c.OnFallback(ctx, promptID)
	}
	if c.logger != nil {
		c.logger.Warn("LLM fallback: основний endpoint недоступний, задачу передано іншому",
			"prompt_id", promptID, "from", first.Role, "from_provider", first.Provider,
			"to", second.Role, "to_provider", second.Provider, "err", err.Error())
	}
	out, err2 := c.callEndpoint(ctx, *second, task, prompt, images)
	if err2 != nil {
		return "", "", fmt.Errorf("%w; fallback %s: %w", err, second.Role, err2)
	}
	return out, second.Model, nil
}
