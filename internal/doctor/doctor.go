// Package doctor probes system binaries, environment configuration, GPU, LLM,
// disk space, and runtime directories before starting the factory.
package doctor

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"time"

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
	LookPath  func(file string) (string, error)
	Run       func(ctx context.Context, name string, args ...string) (string, error)
	HTTPGet   func(ctx context.Context, url string) (int, error)
	FreeBytes func(path string) (uint64, error)
	Now       func() time.Time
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
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
			if err != nil {
				return 0, err
			}
			resp, err := client.Do(req)
			if err != nil {
				return 0, err
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			return resp.StatusCode, nil
		},
		FreeBytes: diskFreeBytes,
		Now:       time.Now,
	}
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
		}
		if deps.FreeBytes == nil {
			deps.FreeBytes = def.FreeBytes
		}
	}

	layout := toolchain.Resolve(root)
	var checks []Check
	checks = append(checks, checkBinaries(ctx, deps, layout)...)
	checks = append(checks, checkEnvAndSystem(ctx, deps, root, envPath)...)
	return checks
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
