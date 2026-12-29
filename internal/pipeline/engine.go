// Package pipeline coordinates topic and donor workflows from footage selection and transcription through rendering, quality checks and export.
package pipeline

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
	"farms/internal/validator"
)

// RunSummary reports how many entities progressed during one pipeline pass.
type RunSummary struct {
	SourcesProcessed     int      `json:"sources_processed"`
	ClipsReady           int      `json:"clips_ready"`
	VariantsRendered     int      `json:"variants_rendered"`
	PublicationsExported int      `json:"publications_exported"`
	PublicationsFailed   int      `json:"publications_failed"`
	DryRun               bool     `json:"dry_run"`
	Warnings             []string `json:"warnings,omitempty"`
}

// Engine executes one deterministic pass over the Phase 2 content factory state machines.
type Engine struct {
	Root          string
	Config        config.Config
	Store         *db.Store
	Runner        *runner.Runner
	LLM           *llm.Client
	Cache         *llm.Cache
	Sanity        *sanity.Gate
	Recipes       *recipes.Catalog
	Layout        toolchain.Layout
	Hardware      toolchain.HardwareProfile
	Logger        *slog.Logger
	ValidatorOpts validator.Options
	RunCmd        validator.RunFunc
	Now           func() time.Time

	alert         func(context.Context, string, string)
	subscriptions db.Subscriptions
	sourceScope   map[string]bool
	scope         map[string]bool // non-nil: targeted run limited to these variant IDs (see runScoped)
	script        *scriptTask     // the script order this engine is working on
	brand         string          // only the work of this brand
	noPlan        bool            // posts are planned by a person, not by this pass
	sourcesOnly   bool            // sourceScope holds the videos a person has chosen, not the subscriptions of the autopilot
}

type transcriptFile struct {
	Language string                `json:"language"`
	Segments []triageTranscriptSeg `json:"segments"`
}

type triageTranscriptSeg struct {
	StartMs      int64   `json:"start_ms"`
	EndMs        int64   `json:"end_ms"`
	Text         string  `json:"text"`
	NoSpeechProb float64 `json:"no_speech_prob"`
}

type extractedClipSpec struct {
	StartMs   int64   `json:"start_ms"`
	EndMs     int64   `json:"end_ms"`
	HookScore float64 `json:"hook_score"`
	HookType  string  `json:"hook_type"`
	Summary   string  `json:"summary"`
}

type extractClipsResult struct {
	Clips []extractedClipSpec `json:"clips"`
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now().UTC()
}

// warn logs a non-fatal per-item problem and records it in the run summary, so isolated
// failures are visible in the CLI/UI instead of being silently dropped.
func (e *Engine) warn(sum *RunSummary, msg string, args ...any) {
	if e.Logger != nil {
		e.Logger.Warn(msg, args...)
	}
	if sum == nil {
		return
	}
	var b strings.Builder
	b.WriteString(msg)
	for i := 0; i+1 < len(args); i += 2 {
		fmt.Fprintf(&b, " %v=%v", args[i], args[i+1])
	}
	sum.Warnings = append(sum.Warnings, b.String())
}

func (e *Engine) runCmd(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	if e.RunCmd != nil {
		out, err := e.RunCmd(ctx, name, args...)
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return out, err
	}
	resolved := name
	if p, _, err := e.Layout.LookPath(name); err == nil {
		resolved = p
	}
	cmd := exec.CommandContext(ctx, resolved, args...)
	cmd.Env = e.Layout.Env(nil)
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return string(out), err
}

// RunOnce drives pending donors, clips, variants, and due manual_outbox publications once.
func (e *Engine) RunOnce(ctx context.Context, bootID string, dryRun bool) (RunSummary, error) {
	var sum RunSummary
	sum.DryRun = dryRun
	if dryRun {
		return e.runDryPreview(ctx)
	}

	var err error
	if e.subscriptions, err = e.Store.Subscriptions(ctx); err != nil {
		return sum, err
	}
	// Without the parts that load donor videos everything else still goes on: what waits for them is named at the end.
	var missing error
	loading := func(err error) error {
		if part := runner.IsMissingPart(err); part != nil {
			missing = part
			return nil
		}
		return err
	}
	if err := loading(e.processPendingSources(ctx, bootID, &sum)); err != nil {
		return sum, err
	}
	if err := loading(e.processTriagedSources(ctx, bootID, &sum)); err != nil {
		return sum, err
	}
	if err := e.refanoutClippedSources(ctx, &sum); err != nil {
		return sum, err
	}
	if err := loading(e.processPendingClips(ctx, bootID, &sum)); err != nil {
		return sum, err
	}
	if e.sourceScope != nil {
		if e.sourcesOnly {
			e.scope, err = e.Store.VariantsOfSources(ctx, e.sourceScope)
		} else {
			e.scope, err = e.Store.SubscribedVariants(ctx)
		}
		if err != nil {
			return sum, err
		}
	}
	if err := e.processPendingVariants(ctx, bootID, &sum); err != nil {
		return sum, err
	}
	if err := e.processMutatedVariants(ctx, bootID, &sum); err != nil {
		return sum, err
	}
	if err := e.processRenderedVariants(ctx, bootID); err != nil {
		return sum, err
	}
	if err := e.scheduleAndExportReady(ctx, &sum); err != nil {
		return sum, err
	}
	return sum, missing
}

func (e *Engine) runDryPreview(ctx context.Context) (RunSummary, error) {
	now := e.now()
	srcs, err := e.Store.ListReadySourcesByStatus(ctx, string(models.SourcePending), now)
	if err != nil {
		return RunSummary{DryRun: true}, err
	}
	clips, _ := e.Store.ListClipsByStatus(ctx, string(models.ClipPending), now)
	vars, _ := e.Store.ListVariantsByStatus(ctx, string(models.VariantPending), now)
	pubs, _ := e.Store.ListOutboxPublications(ctx, string(models.PubScheduled))
	if e.Logger != nil {
		e.Logger.Info("dry-run огляд черги",
			"pending_sources", len(srcs),
			"pending_clips", len(clips),
			"pending_variants", len(vars),
			"scheduled_outbox", len(pubs),
		)
	}
	return RunSummary{
		SourcesProcessed:     len(srcs),
		ClipsReady:           len(clips),
		VariantsRendered:     len(vars),
		PublicationsExported: len(pubs),
		DryRun:               true,
	}, nil
}
