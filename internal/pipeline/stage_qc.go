package pipeline

import (
	"context"
	"encoding/json"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/qc"
)

// processRenderedVariants checks finished files. Videos that pass and belong to a brand or topic
// with auto_approve_policy=qc_pass become READY, everything else waits in REVIEW_BUFFER.
func (e Engine) processRenderedVariants(ctx context.Context, bootID string) error {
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
		if !e.inScope(v.ID) {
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
	rep, err := qc.Inspect(ctx, e.runCmd, video, subs, limits, e.now())
	if ctx.Err() != nil {
		return ctx.Err() // interrupted, recovery repeats the check
	}
	if err != nil { // ffmpeg could not run, which says nothing about the video
		_, err = e.Store.RecordFailure(ctx, db.TableVariants, v.ID, "VALIDATING", models.CoreErrTransient, err.Error(), e.now())
		return err
	}
	// Advisory hints (blurry opening, narration dropouts) never change the verdict.
	if video != "" {
		voice := ""
		for _, name := range []string{"narration.wav", "narration.mp3"} {
			if p := filepath.Join(filepath.Dir(video), name); isFile(p) {
				voice = p
				break
			}
		}
		qc.AddHints(ctx, e.runCmd, &rep, video, voice, e.studioOf(ctx, v.BrandID).VADPauseMs)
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
	if newRoute(v) {
		rep.Hints, clean = append(rep.Hints, qc.Check{Name: "new_route", Detail: "сценарій за жанром завжди чекає перегляду людиною"}), false
	}
	policy, err := e.Store.PolicyFor(ctx, v.BrandID, topicID)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	if rebuild != nil && rep.Status() == db.QCFailed {
		script, repair, repairable, err := e.planRepair(ctx, v, rep, manifest)
		if err != nil {
			return err
		}
		if repairable {
			queued, err := e.Store.QueueQCRebuild(ctx, v.ID, bootID, script, string(raw), e.now(), repair)
			if err != nil {
				return err
			}
			if queued {
				rebuild[v.ID] = true
				return nil
			}
		}
	}
	// The stored length is the one measured in the file, not the clip bounds.
	_, err = e.Store.CompleteVariantQC(ctx, v.ID, rep.Status(), clean && policy.Approve == monetize.ApproveQC, string(raw), rep.DurationSec, e.now())
	return err
}

// newRoute reports a video written by its genre. Until its content is judged automatically, it never approves
// itself, whatever the policy of the brand says.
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
