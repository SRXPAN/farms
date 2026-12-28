package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
)

func TestCleanModelJSONStripsThinkFencesAndProse(t *testing.T) {
	cases := map[string]string{
		"<think>plan {not json}</think>\n```json\n{\"a\":1}\n```":  `{"a":1}`,
		"reasoning with { braces }\n</think>\n\n{\"a\":1}":         `{"a":1}`, // template opened <think>
		"<THINK>x</THINK>{\"a\":1}":                                `{"a":1}`,
		"```json {\"a\":1}```":                                     `{"a":1}`,
		"Sure! Here is JSON:\n{\"a\":{\"b\":2}}\nHope this helps.": `{"a":{"b":2}}`,
		"\n\n{\"hook_text\": \"Coffee wakes you up\"}":             `{"hook_text": "Coffee wakes you up"}`, // real LM Studio reply
		"[1, 2]": `[1, 2]`,
	}
	for in, want := range cases {
		if got := cleanModelJSON(in); got != want {
			t.Errorf("cleanModelJSON(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTaskClassAndTemperature(t *testing.T) {
	if TaskClassOf("caption") != TaskRoutine || TaskClassOf("extract_clips") != TaskStrict || TaskClassOf("brand_new_prompt") != TaskStrict {
		t.Fatal("caption must be routine; extract_clips and unknown prompts strict (cloud)")
	}
	if TaskRoutine.Temperature() != 0.5 || TaskStrict.Temperature() != 0.3 {
		t.Fatal("temperatures must be 0.5 (routine) and 0.3 (strict)")
	}
}

type recorded struct {
	mu   sync.Mutex
	reqs []map[string]any
	auth []string
}

func (r *recorded) add(body map[string]any, auth string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, body)
	r.auth = append(r.auth, auth)
}

// llmServer answers every chat completion with content; status != 200 replies with that code.
func llmServer(t *testing.T, rec *recorded, status int, content string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rec.add(body, r.Header.Get("Authorization"))
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"overloaded"}`))
			return
		}
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
		_, _ = w.Write(b)
	}))
}

func hybridConfig(cloudURL, localURL string) config.Config {
	return config.Config{LLMProvider: "gemini", LLMBaseURL: cloudURL, LLMAPIKey: "AIza-test", LLMModel: "gemini-2.5-flash",
		LLMRoutingMode: "hybrid", LocalLLMBaseURL: localURL, LocalLLMModel: "qwen/qwen3.5-9b"}
}

func promptsFor(t *testing.T, ids ...string) map[string]LoadedPrompt {
	t.Helper()
	dir := t.TempDir()
	out := map[string]LoadedPrompt{}
	for _, id := range ids {
		_ = os.WriteFile(filepath.Join(dir, id+".md"), []byte(id+" task {{correction_feedback}}"), 0o644)
		p, err := LoadPrompt(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		out[id] = p
	}
	return out
}

type hookOut struct {
	HookText string `json:"hook_text"`
}

func TestHybridRoutesCaptionLocalAndExtractClipsCloud(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, 200, `{"hook_text":"cloud"}`)
	defer cloud.Close()
	local := llmServer(t, &localRec, 200, "<think>reasoning {x}</think>\n```json\n{\"hook_text\":\"local\"}\n```")
	defer local.Close()

	var gpu atomic.Int32
	c := NewClient(hybridConfig(cloud.URL, local.URL+"/v1"), nil, nil).
		WithGPULock(func(context.Context) (func(), error) { gpu.Add(1); return func() {}, nil })
	p := promptsFor(t, "caption", "extract_clips")

	capRes, _, err := CompleteJSON[hookOut](context.Background(), c, GenerateRequest{Prompt: p["caption"]}, nil)
	if err != nil || capRes.HookText != "local" {
		t.Fatalf("caption must be served by local LM Studio (think/fence stripped): %+v %v", capRes, err)
	}
	ex, _, err := CompleteJSON[hookOut](context.Background(), c, GenerateRequest{Prompt: p["extract_clips"]}, nil)
	if err != nil || ex.HookText != "cloud" {
		t.Fatalf("extract_clips must be served by cloud Gemini: %+v %v", ex, err)
	}
	if gpu.Load() != 1 {
		t.Errorf("GPU_LOCK must be taken only for the local call, got %d", gpu.Load())
	}

	lb, cb := localRec.reqs[0], cloudRec.reqs[0]
	if lb["temperature"] != 0.5 || lb["presence_penalty"] != float64(0) || lb["reasoning_effort"] != "none" || lb["model"] != "qwen/qwen3.5-9b" {
		t.Errorf("local caption request params wrong: %v", lb)
	}
	if _, has := lb["response_format"]; has {
		t.Error("LM Studio must not receive response_format=json_object")
	}
	if cb["temperature"] != 0.3 || cb["presence_penalty"] != float64(0) || cb["response_format"] == nil || cloudRec.auth[0] != "Bearer AIza-test" {
		t.Errorf("cloud extract request params wrong: %v auth=%q", cb, cloudRec.auth[0])
	}
	if _, has := cb["reasoning_effort"]; has {
		t.Error("reasoning_effort=none is LM Studio-only")
	}
}

func TestHybridCaptionFallsBackToCloudWhenLMStudioIsDown(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, 200, `{"hook_text":"cloud"}`)
	defer cloud.Close()
	dead := llmServer(t, &localRec, 200, "")
	deadURL := dead.URL + "/v1"
	dead.Close() // connection refused from now on

	var logBuf bytes.Buffer
	cfg := hybridConfig(cloud.URL, deadURL)
	cfg.Extras = map[string]string{"LLM_PAID_FALLBACK": "true"}
	c := NewClient(cfg, nil, nil).WithLogger(slog.New(slog.NewTextHandler(&logBuf, nil)))
	start := time.Now()
	res, _, err := CompleteJSON[hookOut](context.Background(), c, GenerateRequest{Prompt: promptsFor(t, "caption")["caption"]}, nil)
	if err != nil || res.HookText != "cloud" {
		t.Fatalf("caption must fall back to Gemini when LM Studio refuses connections: %+v %v", res, err)
	}
	if time.Since(start) > 5*time.Second {
		t.Error("a refused localhost must fail fast (no retry/backoff) before falling back")
	}
	if !strings.Contains(logBuf.String(), "LLM fallback") || !strings.Contains(logBuf.String(), "from=local") {
		t.Errorf("fallback must be logged as a warning, log=%q", logBuf.String())
	}
}

func TestHybridStrictTaskFallsBackToLocalOnCloud429(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, http.StatusTooManyRequests, "")
	defer cloud.Close()
	local := llmServer(t, &localRec, 200, `{"hook_text":"local"}`)
	defer local.Close()

	c := NewClient(hybridConfig(cloud.URL, local.URL+"/v1"), nil, nil)
	c.sleep = func(context.Context, time.Duration) error { return nil } // skip Retry-After waits
	res, _, err := CompleteJSON[hookOut](context.Background(), c, GenerateRequest{Prompt: promptsFor(t, "extract_clips")["extract_clips"]}, nil)
	if err != nil || res.HookText != "local" {
		t.Fatalf("extract_clips must fall back to live LM Studio after cloud 429s: %+v %v", res, err)
	}
	if len(cloudRec.reqs) != 4 || len(localRec.reqs) != 1 {
		t.Errorf("want 4 cloud attempts then 1 local, got cloud=%d local=%d", len(cloudRec.reqs), len(localRec.reqs))
	}
	if c.rateLimitUntil[config.RoleLocal].After(time.Now()) {
		t.Error("a cloud 429 must not throttle the local endpoint")
	}
}

func TestSingleModeNeverFallsBack(t *testing.T) {
	var rec recorded
	cloud := llmServer(t, &rec, http.StatusInternalServerError, "")
	defer cloud.Close()
	c := NewClient(config.Config{LLMProvider: "gemini", LLMBaseURL: cloud.URL, LLMAPIKey: "k", LLMModel: "m"}, nil, nil)
	if _, _, err := CompleteJSON[hookOut](context.Background(), c, GenerateRequest{Prompt: promptsFor(t, "caption")["caption"]}, nil); err == nil {
		t.Fatal("single mode has no fallback endpoint: the cloud 500 must surface")
	}
}

func TestLocalRetriesSilentlyWithoutRejectedReasoningEffort(t *testing.T) {
	var calls atomic.Int32
	var second map[string]any
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"Unrecognized key: reasoning_effort"}`))
			return
		}
		second = body
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\": true}"}}]}`))
	}))
	defer local.Close()
	c := NewClient(config.Config{LLMProvider: "lmstudio", LLMBaseURL: local.URL + "/v1", LLMModel: "qwen/qwen3.5-9b"}, nil, nil)
	if _, err := c.TestCompletion(context.Background(), ""); err != nil {
		t.Fatalf("must retry without reasoning_effort: %v", err)
	}
	if _, has := second["reasoning_effort"]; has || calls.Load() != 2 {
		t.Errorf("second request must drop reasoning_effort (calls=%d body=%v)", calls.Load(), second)
	}
}

// Vision prompts (images) go to the cloud endpoint only — even in hybrid mode — as OpenAI-style
// image_url parts, and never fall back to the text-only local model.
func TestVisionIsCloudOnlyWithImagePartsAndNoFallback(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, http.StatusInternalServerError, "")
	defer cloud.Close()
	local := llmServer(t, &localRec, 200, `{"hook_text":"local"}`)
	defer local.Close()
	c := NewClient(hybridConfig(cloud.URL, local.URL+"/v1"), nil, nil)
	c.sleep = func(context.Context, time.Duration) error { return nil }
	img := Image{MIME: "image/jpeg", Data: []byte("\xff\xd8sheet")}
	_, _, err := CompleteJSON[hookOut](context.Background(), c,
		GenerateRequest{Prompt: promptsFor(t, "topic_vision_tag")["topic_vision_tag"], Images: []Image{img}}, nil)
	if err == nil || len(localRec.reqs) != 0 {
		t.Fatalf("Vision must not fall back to the local text model: err=%v local_calls=%d", err, len(localRec.reqs))
	}
	parts, ok := cloudRec.reqs[0]["messages"].([]any)[0].(map[string]any)["content"].([]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("Vision content must be [text, image_url] parts: %v", cloudRec.reqs[0]["messages"])
	}
	url := parts[1].(map[string]any)["image_url"].(map[string]any)["url"].(string)
	if !strings.HasPrefix(url, "data:image/jpeg;base64,") {
		t.Errorf("image must be inlined as a data URL, got %.40s", url)
	}
	if imagesDigest([]Image{img}) == imagesDigest([]Image{{MIME: "image/jpeg", Data: []byte("other")}}) {
		t.Error("different sheets must produce different cache keys")
	}
}

func TestWithRoutePinsStrictPromptsToTheChosenEndpoint(t *testing.T) {
	var cloudRec, localRec recorded
	cloud := llmServer(t, &cloudRec, 200, `{"hook_text":"cloud"}`)
	defer cloud.Close()
	local := llmServer(t, &localRec, 200, `{"hook_text":"local"}`)
	defer local.Close()
	c := NewClient(hybridConfig(cloud.URL, local.URL+"/v1"), nil, nil).
		WithGPULock(func(context.Context) (func(), error) { return func() {}, nil })
	p := promptsFor(t, "extract_clips")

	pinned, _, err := CompleteJSON[hookOut](WithRoute(context.Background(), "local"), c, GenerateRequest{Prompt: p["extract_clips"]}, nil)
	if err != nil || pinned.HookText != "local" {
		t.Fatalf("a brand that chose the local model must get it for strict prompts: %+v %v", pinned, err)
	}
	if first, second := c.route(WithRoute(context.Background(), "cloud"), TaskRoutine); first.IsLocal() || second != nil {
		t.Fatalf("cloud pin must never fall back to the local model: %+v %v", first, second)
	}
	if first, _ := c.route(WithRoute(context.Background(), "local"), TaskVision); first.IsLocal() {
		t.Fatal("Vision must stay in the cloud whatever the pin")
	}
}
