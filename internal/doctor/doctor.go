// Package doctor probes system binaries, environment configuration, GPU, LLM,
// disk space, and runtime directories before starting the factory.
package doctor

import (
	"bytes"
	"context"
	"errors"
	"farms/internal/publisher"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"

	"farms/internal/components"
	"farms/internal/diskguard"
	"farms/internal/toolchain"
)

// Status represents the outcome of a single diagnostic check.
type Status string

const (
	StatusOK   Status = "OK"
	StatusWARN Status = "WARN"
	StatusFAIL Status = "FAIL"
	StatusSKIP Status = "SKIP"
)

// Check holds the result of a single diagnostic probe.
type Check struct {
	Name     string `json:"name"`
	Status   Status `json:"status"`
	Detail   string `json:"detail"`
	Required bool   `json:"required"`
}

// Deps injects OS, process, network, disk, and time dependencies for testability.
type Deps struct {
	ProbeBrowser func(context.Context) (string, error)
	ProbeTTS     func(context.Context, string, string, string) (string, error)
	LookPath     func(file string) (string, error)
	Run          func(ctx context.Context, name string, args ...string) (string, error)
	HTTPGet      func(ctx context.Context, url string) (int, error)
	FreeBytes    func(path string) (uint64, error)
	Now          func() time.Time
	// HTTPGetAuth is HTTPGet with an optional Bearer token (cloud LLM endpoint probes). When nil,
	// it falls back to HTTPGet without the header, so mocked HTTPGet never reaches the network.
	HTTPGetAuth func(ctx context.Context, url, bearer string) (int, error)
	// HTTPPostJSON sends a JSON body and returns status + (truncated) body. It powers the real
	// LLM_MODEL probe; when nil (mocked deps) the probe is skipped and nothing hits the network.
	HTTPPostJSON func(ctx context.Context, url, bearer string, body []byte) (int, []byte, error)
	// Installed is true for a copy made by Setup: programs of a developer are not expected there.
	Installed bool
	waitScale time.Duration
}

// DefaultDeps returns production dependencies bound to the local OS from the current directory.
func DefaultDeps() Deps {
	return DefaultDepsForRoot(".")
}

// DefaultDepsForRoot returns production dependencies bound to the bundled toolchain under root.
func DefaultDepsForRoot(root string) Deps {
	layout := toolchain.Resolve(root)
	client := &http.Client{Timeout: 3 * time.Second}
	return Deps{
		ProbeBrowser: func(ctx context.Context) (string, error) { return publisher.Probe(ctx, root) },
		ProbeTTS:     probeTTS,
		LookPath: func(file string) (string, error) {
			p, _, err := layout.LookPath(file)
			return p, err
		},
		Run: func(ctx context.Context, name string, args ...string) (string, error) {
			resolved := name
			if p, _, err := layout.LookPath(name); err == nil {
				resolved = p
			}
			cmd := exec.CommandContext(ctx, resolved, args...)
			cmd.Env = layout.Env(nil)
			cmd.WaitDelay = 2 * time.Second
			var out bytes.Buffer
			cmd.Stdout = &out
			cmd.Stderr = &out
			err := cmd.Run()
			return strings.TrimSpace(out.String()), err
		},
		HTTPGet: func(ctx context.Context, url string) (int, error) {
			return httpGetStatus(ctx, client, url, "")
		},
		HTTPGetAuth: func(ctx context.Context, url, bearer string) (int, error) {
			return httpGetStatus(ctx, client, url, bearer)
		},
		HTTPPostJSON: func(ctx context.Context, url, bearer string, body []byte) (int, []byte, error) {
			return httpPostJSON(ctx, &http.Client{Timeout: 20 * time.Second}, url, bearer, body)
		},
		FreeBytes: diskguard.FreeBytes,
		Now:       time.Now,
	}
}

func httpGetStatus(ctx context.Context, client *http.Client, url, bearer string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, nil
}

func httpPostJSON(ctx context.Context, client *http.Client, url, bearer string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	return resp.StatusCode, out, nil
}

// Run executes all diagnostic checks against root and envPath.
func Run(ctx context.Context, deps Deps, root, envPath string) []Check {
	if deps.Now == nil {
		deps.Now = time.Now
	}
	if deps.LookPath == nil || deps.Run == nil || deps.HTTPGet == nil || deps.FreeBytes == nil {
		def := DefaultDepsForRoot(root)
		if deps.LookPath == nil {
			deps.LookPath = def.LookPath
		}
		if deps.Run == nil {
			deps.Run = def.Run
		}
		if deps.HTTPGet == nil {
			deps.HTTPGet = def.HTTPGet
			if deps.HTTPGetAuth == nil {
				deps.HTTPGetAuth = def.HTTPGetAuth
			}
			if deps.HTTPPostJSON == nil {
				deps.HTTPPostJSON = def.HTTPPostJSON
			}
		}
		if deps.FreeBytes == nil {
			deps.FreeBytes = def.FreeBytes
		}
	}
	if deps.HTTPGetAuth == nil {
		get := deps.HTTPGet
		deps.HTTPGetAuth = func(ctx context.Context, url, _ string) (int, error) { return get(ctx, url) }
	}

	layout := toolchain.Resolve(root)
	deps.Installed = deps.Installed || components.Managed(root)
	var checks []Check
	checks = append(checks, checkBinaries(ctx, deps, layout)...)
	checks = append(checks, checkEnvAndSystem(ctx, deps, root, envPath)...)
	checks = append(checks, checkAutostart(ctx, deps))
	checks = append(checks, CheckFastEmbedModels(root))
	return checks
}

const maxDoctorWorkers = 4

// runGroups executes independent diagnostic task functions concurrently (bounded by limit)
// and concatenates their results in exact input order.
func runGroups(limit int, tasks []func() []Check) []Check {
	if len(tasks) == 0 {
		return nil
	}
	if limit <= 1 || len(tasks) == 1 {
		var out []Check
		for _, task := range tasks {
			out = append(out, task()...)
		}
		return out
	}
	if limit > len(tasks) {
		limit = len(tasks)
	}
	results := make([][]Check, len(tasks))
	sem := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, task := range tasks {
		i, task := i, task
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = task()
		}()
	}
	wg.Wait()
	total := 0
	for _, r := range results {
		total += len(r)
	}
	out := make([]Check, 0, total)
	for _, r := range results {
		out = append(out, r...)
	}
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if idx := strings.IndexAny(s, "\r\n"); idx >= 0 {
		return strings.TrimSpace(s[:idx])
	}
	return s
}

func formatRunErr(err error, out string) string {
	line := firstLine(out)
	if line != "" {
		return line
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "перевищено тайм-аут виконання"
	}
	return err.Error()
}
