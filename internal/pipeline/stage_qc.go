package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/qc"
)

// processRenderedVariants checks finished files. Videos that pass and belong to a brand or topic
// with auto_approve_policy=qc_pass become READY, everything else waits in REVIEW_BUFFER.
func (e Engine) processRenderedVariants(ctx context.Context, bootID string) error {
	ctx = db.Leased(ctx, bootID)
	// A scoped or manual pass may have no future tick. Re-render only the variants we just queued,
	// at most MaxQCRepairs times, then give the final verdict.
	for range db.MaxQCRepairs {
		rebuild := map[string]bool{}
		if err := e.validateRenderedPass(ctx, bootID, rebuild); err != nil || len(rebuild) == 0 {
			return err
		}
		e.scope = rebuild
		if err := e.processMutatedVariants(ctx, bootID, &RunSummary{}); err != nil {
			return err
		}
	}
	return e.validateRenderedPass(ctx, bootID, nil)
}

func (e *Engine) validateRenderedPass(ctx context.Context, bootID string, rebuild map[string]bool) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantRendered), e.now())
	if err != nil {
		return err
	}
	for _, v := range vars {
		if !e.inScope(v.ID, v.BrandID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		claimed, clErr := e.Store.ClaimJob(ctx, db.TableVariants, v.ID, "RENDERED", "VALIDATING", bootID, e.now())
		if clErr != nil || !claimed {
			continue
		}
		if err := e.checkQuality(ctx, v, bootID, rebuild); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) checkQuality(ctx context.Context, v db.Variant, bootID string, rebuild map[string]bool) error {
	limits, topicID, err := e.qcLimits(ctx, v)
	if err != nil {
		return err
	}
	video, subs := "", ""
	if v.VideoPath != nil {
		video = *v.VideoPath
		subs = filepath.Join(filepath.Dir(video), "subs.ass")
	}
	var manifest renderManifest
	if json.Unmarshal([]byte(v.RenderManifest), &manifest) == nil {
		limits.ExpectedSec, limits.HostSide = float64(manifest.ExpectedMs)/1000, manifest.MascotSide
	}
	sum := db.FileSHA256(video) // before the look: a file that changes during it does not match later
	rep, err := qc.Inspect(ctx, e.runCmd, video, subs, limits, e.now())
	if ctx.Err() != nil {
		return ctx.Err() // interrupted, recovery repeats the check
	}
	if err != nil { // ffmpeg could not run, which says nothing about the video
		_, err = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "VALIDATING", models.CoreErrTransient, err.Error(), e.now())
		return err
	}
	rep.Video = sum
	// Advisory hints (blurry opening, narration dropouts) never change the verdict.
	if video != "" {
		qc.AddHints(ctx, e.runCmd, &rep, video, voiceFile(video), e.studioOf(ctx, v.BrandID).VADPauseMs)
	}
	clean := true
	if hint, ok := manifest.Composition.hint(); ok {
		rep.Hints, clean = append(rep.Hints, hint), !manifest.Composition.Clash
	}
	if hint, ok := manifest.Frame.hint(); ok {
		rep.Hints, clean = append(rep.Hints, hint), false
	}
	if hint, ok := manifest.Speech.hint(); ok { // a doubtful word needs an ear, not an automatic approval
		rep.Hints, clean = append(rep.Hints, hint), false
	}
	for _, look := range []func() (qc.Check, bool){manifest.hostHint, manifest.Captions.hint, manifest.driftHint} {
		if hint, ok := look(); ok {
			rep.Hints = append(rep.Hints, hint)
		}
	}
	policy, err := e.Store.PolicyFor(ctx, v.BrandID, topicID)
	if err != nil {
		return err
	}
	if rebuild != nil && rep.Status() == db.QCFailed {
		script, repair, repairable, err := e.planRepair(ctx, v, rep, manifest)
		if err != nil {
			return err
		}
		if repairable {
			queued, err := e.requeue(ctx, v, bootID, script, rep, repair)
			if err != nil {
				return err
			}
			if queued {
				rebuild[v.ID] = true
				return nil
			}
		}
	}
	var decision *db.Decision
	if newRoute(v) {
		var final FinalReport
		final, decision, err = e.examine(ctx, v, manifest, rep, func(r FinalReport) (bool, error) {
			script, repair, ok := planMend(v, manifest, r)
			if !ok || rebuild == nil {
				return false, nil
			}
			again := rep
			again.Hints = append(slices.Clone(rep.Hints), r.hint())
			return e.requeue(ctx, v, bootID, script, again, repair)
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil { // the check itself broke down, which says nothing about the video
			_, err = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "VALIDATING", models.CoreErrTransient, err.Error(), e.now())
			return err
		}
		if decision == nil {
			rebuild[v.ID] = true
			return nil
		}
		rep.Hints = append(rep.Hints, final.hint())
	} else if v.RecipeID == db.TopicRecipeID {
		hint, ok, err := e.oldRoute(ctx, v)
		if err != nil {
			return err
		}
		if !ok {
			rep.Hints, clean = append(rep.Hints, hint), false
		}
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	// The stored length is the one measured in the file, not the clip bounds.
	_, err = e.Store.CompleteReview(ctx, v.ID, db.Completion{QC: rep.Status(), Approve: clean && policy.Approve == monetize.ApproveQC, Report: string(raw),
		Duration: rep.DurationSec, Decision: decision, Boot: bootID}, e.now())
	return err
}

// requeue sends the video to another montage. What the repair must not reuse is removed before.
func (e *Engine) requeue(ctx context.Context, v db.Variant, boot, script string, rep qc.Report, repair db.QCRepair) (bool, error) {
	raw, err := json.Marshal(rep)
	if err != nil {
		return false, err
	}
	video := ""
	if v.VideoPath != nil {
		video = *v.VideoPath
	}
	repair.Video = db.FileSHA256(video)
	queued, err := e.Store.QueueQCRebuild(ctx, v.ID, boot, script, string(raw), e.now(), repair)
	if err == nil && queued && repair.Redraw {
		err = forgetDrawings(video)
	}
	return queued, err
}

// oldRoute holds a video that nobody has read: without a promise at the start, or with footage whose rights are not
// known, it waits for a person whatever the policy says.
func (e *Engine) oldRoute(ctx context.Context, v db.Variant) (qc.Check, bool, error) {
	var story topicStoryboard
	if json.Unmarshal([]byte(v.ScriptJSON), &story) != nil || strings.TrimSpace(story.HookText) == "" {
		return qc.Check{Name: "hook", Detail: "на початку немає напису з обіцянкою, перегляньте ролик"}, false, nil
	}
	if clone, err := e.Store.CheckedClone(ctx, v.ID); err != nil || clone {
		return qc.Check{Name: "clone", Detail: "це переклад перевіреного ролика, новий текст ще ніхто не звіряв"}, false, err
	}
	shots, err := e.Store.FootageStates(ctx, v.ID)
	if err != nil {
		return qc.Check{}, false, err
	}
	for _, sh := range shots {
		if sh.Refused != "" {
			return qc.Check{Name: "rights", Detail: fmt.Sprintf("кадр «%s»: %s", sh.Name, sh.Refused)}, false, nil
		}
	}
	return qc.Check{}, true, nil
}

// newRoute reports a video written by its genre. Its content is judged after the technical check (final_check.go).
func newRoute(v db.Variant) bool {
	var story struct {
		Genre string `json:"genre"`
	}
	return json.Unmarshal([]byte(v.ScriptJSON), &story) == nil && story.Genre != ""
}

// qcLimits uses the preset a topic script was written for. Donor clips keep the validator range.
func (e *Engine) qcLimits(ctx context.Context, v db.Variant) (l qc.Limits, topicID string, err error) {
	u, err := e.Store.GetStudioU3(ctx, v.BrandID)
	if err != nil {
		return l, "", err
	}
	if v.RecipeID != db.TopicRecipeID {
		o := e.ValidatorOpts.WithDefaults()
		// Cuts land on whole frames, so a 60 s clip may measure slightly more.
		return qc.Limits{Name: "clip", MinSec: o.MinDurationSec, MaxSec: o.MaxDurationSec + 0.5}.WithBrand(u), "", nil
	}
	p, err := e.Store.VariantPreset(ctx, v.ID)
	if err != nil {
		return l, "", err
	}
	var story struct {
		TopicID string `json:"topic_id"`
	}
	_ = json.Unmarshal([]byte(v.ScriptJSON), &story)
	return qc.Limits{Name: p.ID, MinSec: p.MinVideoSec, MaxSec: p.MaxVideoSec}.WithBrand(u), story.TopicID, nil
}
