package runner

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"farms/internal/events"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/toolchain"
)

// MaxJSONLLineBytes allows large transcript/batch JSONL payloads up to 16 MB.
const MaxJSONLLineBytes = 16 * 1024 * 1024

// ErrSecretInArgv indicates a secret credential was detected inside subprocess argv.
var ErrSecretInArgv = errors.New("заборонено передавати секрети в CLI-аргументах підпроцесу")

// EntityRef provides fallback entity metadata for batch item events.
type EntityRef struct {
	Type models.EntityType
	ID   string
}

// Call defines one adapter execution request and its lock/redaction metadata.
type Call struct {
	BeforePublish func(context.Context) error
	Manifest      models.AdapterManifest
	AdapterDir    string
	Request       models.AdapterRequest
	Env           []string
	Locks         []orchestrator.LockKey
	ItemBrands    map[string]string
	ItemEntities  map[string]EntityRef
}

// Outcome captures the final adapter result, isolated per-item completions, and redacted diagnostics.
type Outcome struct {
	Result      *models.AdapterResult
	DoneItems   map[string]string
	CoreErr     models.CoreErrorCode
	ErrorReason string
	Stderr      string
	ExitCode    int
}

// Runner executes adapter subprocesses with OS job isolation, watchdogs, and event routing.
type Runner struct {
	pools    *orchestrator.Pools
	bus      *events.Bus
	redactor *events.Redactor
	logger   *slog.Logger
	layout   toolchain.Layout
}

// New creates a Runner. pools, bus, redactor, or logger may be nil in isolated unit tests.
func New(pools *orchestrator.Pools, bus *events.Bus, redactor *events.Redactor, logger *slog.Logger) *Runner {
	if redactor == nil {
		redactor = events.NewRedactor()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		pools:    pools,
		bus:      bus,
		redactor: redactor,
		logger:   logger,
		layout:   toolchain.Resolve("."),
	}
}

// WithToolchain overrides the resolved portable toolchain layout for subprocess execution.
func (r *Runner) WithToolchain(layout toolchain.Layout) *Runner {
	r.layout = layout
	return r
}

// Execute validates argv, acquires ordered resource locks, runs the adapter with watchdogs,
// streams JSONL PipelineEvents, and preserves completed batch items on partial timeout/failure.
func (r *Runner) Execute(ctx context.Context, call Call) (Outcome, error) {
	out := Outcome{DoneItems: make(map[string]string)}

	if err := ValidateManifest(call.Manifest); err != nil {
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(err.Error())
		return out, err
	}
	for _, arg := range call.Manifest.EntryCommand {
		if r.redactor.ContainsSecret(arg) {
			out.CoreErr = models.CoreErrTransient
			out.ErrorReason = ErrSecretInArgv.Error()
			return out, ErrSecretInArgv
		}
	}

	locks := append([]orchestrator.LockKey(nil), call.Locks...)
	if call.Manifest.GPURequired && len(locks) == 0 {
		locks = append(locks, orchestrator.GPULock())
	}
	if r.pools != nil && len(locks) > 0 {
		release, err := r.pools.AcquireOrdered(ctx, locks...)
		if err != nil {
			return out, err
		}
		defer release()
	}

	// Adapters run with cwd = AdapterDir, so a relative workdir would resolve inside the adapter
	// folder. Always hand them an absolute workdir (resolved against the core's cwd).
	if wd := strings.TrimSpace(call.Request.Workdir); wd != "" && !filepath.IsAbs(wd) {
		if abs, aErr := filepath.Abs(wd); aErr == nil {
			call.Request.Workdir = abs
		}
	}
	reqBytes, err := json.Marshal(call.Request)
	if err != nil {
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(err.Error())
		return out, err
	}

	entryCmd := append([]string(nil), call.Manifest.EntryCommand...)
	if len(entryCmd) > 0 {
		if resolved, _, lookErr := r.layout.LookPath(entryCmd[0]); lookErr == nil {
			entryCmd[0] = resolved
		}
	}

	if strings.TrimSpace(call.Request.Workdir) != "" {
		if mkErr := os.MkdirAll(call.Request.Workdir, 0o755); mkErr != nil {
			out.CoreErr = models.CoreErrTransient
			out.ErrorReason = r.redactor.Redact(mkErr.Error())
			return out, mkErr
		}
	}
	procDir := call.Request.Workdir
	if strings.TrimSpace(call.AdapterDir) != "" {
		procDir = call.AdapterDir
	}

	proc, err := spawnManaged(entryCmd, procDir, withUTF8(r.layout.Env(call.Env)))
	if err != nil {
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(err.Error())
		return out, err
	}

	if err := writeRequestStdin(proc.Stdin(), reqBytes); err != nil {
		_ = proc.KillTree()
		_, _ = proc.Wait()
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(err.Error())
		return out, err
	}

	var stderrBuf strings.Builder
	var stderrWG sync.WaitGroup
	stderrWG.Add(1)
	go func() {
		defer stderrWG.Done()
		raw, _ := io.ReadAll(io.LimitReader(proc.Stderr(), 256*1024))
		_ = proc.Stderr().Close()
		stderrBuf.WriteString(r.redactor.Redact(string(raw)))
	}()

	var lastActivity atomic.Int64
	lastActivity.Store(time.Now().UnixNano())
	var timedOut atomic.Bool

	watchDone := make(chan struct{})
	var watchWG sync.WaitGroup
	watchWG.Add(1)
	go func() {
		defer watchWG.Done()
		r.runWatchdog(ctx, proc, call.Manifest, &lastActivity, &timedOut, watchDone)
	}()

	scanErr := r.readStdout(ctx, proc.Stdout(), call, &lastActivity, &out)
	_ = proc.Stdout().Close()

	close(watchDone)
	watchWG.Wait()
	stderrWG.Wait()

	exitCode, waitErr := proc.Wait()
	out.ExitCode = exitCode
	out.Stderr = strings.TrimSpace(stderrBuf.String())

	return r.finalizeOutcome(ctx, out, timedOut.Load(), scanErr, waitErr)
}

func writeRequestStdin(w io.WriteCloser, payload []byte) error {
	_, writeErr := w.Write(append(payload, '\n'))
	closeErr := w.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func (r *Runner) runWatchdog(
	ctx context.Context,
	proc *managedProc,
	m models.AdapterManifest,
	lastActivity *atomic.Int64,
	timedOut *atomic.Bool,
	done <-chan struct{},
) {
	started := time.Now()
	totalLimit := time.Duration(m.TimeoutSec) * time.Second
	idleLimit := time.Duration(m.IdleTimeoutSec) * time.Second

	tickEvery := 250 * time.Millisecond
	if idleLimit < tickEvery {
		tickEvery = idleLimit / 2
	}
	ticker := time.NewTicker(tickEvery)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ctx.Done():
			timedOut.Store(true)
			_ = proc.KillTree()
			return
		case now := <-ticker.C:
			last := time.Unix(0, lastActivity.Load())
			if now.Sub(started) >= totalLimit || now.Sub(last) >= idleLimit {
				timedOut.Store(true)
				_ = proc.KillTree()
				return
			}
		}
	}
}

func (r *Runner) readStdout(
	ctx context.Context,
	stdout io.ReadCloser,
	call Call,
	lastActivity *atomic.Int64,
	out *Outcome,
) error {
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), MaxJSONLLineBytes)

	for sc.Scan() {
		lastActivity.Store(time.Now().UnixNano())
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}

		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			r.logger.Warn("ігноровано не-JSON рядок від адаптера", "adapter", call.Manifest.Name, "line", r.redactor.Redact(line))
			continue
		}

		switch envelope.Type {
		case "event":
			var ev models.PipelineEvent
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				continue
			}
			if ev.StepLabel == "publish_commit" && call.BeforePublish != nil && ev.JobID == call.Request.JobID {
				if err := call.BeforePublish(ctx); err != nil {
					return err
				}
			}
			r.handleEvent(ctx, call, ev, out)
		case "result":
			var res models.AdapterResult
			if err := json.Unmarshal([]byte(line), &res); err != nil {
				return fmt.Errorf("некоректний result JSON: %w", err)
			}
			res.ErrorReason = r.redactor.Redact(res.ErrorReason)
			for i := range res.Items {
				res.Items[i].ErrorReason = r.redactor.Redact(res.Items[i].ErrorReason)
			}
			out.Result = &res
		}
	}
	return sc.Err()
}

func (r *Runner) handleEvent(ctx context.Context, call Call, ev models.PipelineEvent, out *Outcome) {
	if ev.BrandID == nil && ev.ItemID != "" {
		if b, ok := call.ItemBrands[ev.ItemID]; ok && b != "" {
			ev.BrandID = &b
		}
	}
	if ev.ItemID != "" {
		if ref, ok := call.ItemEntities[ev.ItemID]; ok {
			if ev.EntityType == "" {
				ev.EntityType = ref.Type
			}
			if ev.EntityID == "" {
				ev.EntityID = ref.ID
			}
		}
	}
	ev.StepLabel = r.redactor.Redact(ev.StepLabel)

	if r.bus != nil {
		if err := r.bus.Publish(ctx, ev); err != nil {
			r.logger.Error("помилка запису PipelineEvent", "err", err)
		}
	}

	if ev.Status == models.NodeDone && ev.ItemID != "" && ev.ArtifactPath != nil {
		path := strings.TrimSpace(*ev.ArtifactPath)
		if path != "" && !strings.HasSuffix(path, ".part") {
			if info, err := os.Stat(path); err == nil && !info.IsDir() && info.Size() > 0 {
				out.DoneItems[ev.ItemID] = path
			}
		}
	}
}

func (r *Runner) finalizeOutcome(
	ctx context.Context,
	out Outcome,
	timedOut bool,
	scanErr, waitErr error,
) (Outcome, error) {
	if timedOut || ctx.Err() != nil {
		out.CoreErr = models.CoreErrTimeout
		out.ErrorReason = r.redactor.Redact("перевищено тайм-аут адаптера (watchdog)")
		return out, fmt.Errorf("%s: %s", out.CoreErr, out.ErrorReason)
	}
	if scanErr != nil {
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(scanErr.Error())
		return out, scanErr
	}
	if out.Result == nil {
		out.CoreErr = models.CoreErrTransient
		reason := fmt.Sprintf("адаптер завершився без result JSON (exit=%d)", out.ExitCode)
		if waitErr != nil {
			reason = fmt.Sprintf("%s: %v", reason, waitErr)
		}
		out.ErrorReason = r.redactor.Redact(reason)
		return out, errors.New(out.ErrorReason)
	}
	if !out.Result.OK {
		out.CoreErr = models.CoreErrorCode(out.Result.ErrorCode)
		out.ErrorReason = out.Result.ErrorReason
		return out, fmt.Errorf("%s: %s", out.CoreErr, out.ErrorReason)
	}
	if waitErr != nil || out.ExitCode != 0 {
		out.CoreErr = models.CoreErrTransient
		out.ErrorReason = r.redactor.Redact(fmt.Sprintf("ненульовий код виходу адаптера: %d", out.ExitCode))
		return out, errors.New(out.ErrorReason)
	}
	return out, nil
}
