package pipeline

import (
	"context"
	"errors"
	"math"
	"strings"

	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/staging"
)

const (
	ownReserve  = 1.25 // the estimate of a voice is not exact, so a clip has to last a little longer
	ownHostSec  = 8.0  // the host changes the pose at least this often
	ownSceneSec = 12.0 // one clip on the screen without a cut gets dull
)

type ownPart struct {
	text  string
	sec   float64
	clips []db.TopicShot
}

// cutOwn joins sentences into scenes. Every clip is shown once, in the order of the author, and never stretched or
// looped: what the clips do not cover is told by the host.
func cutOwn(lines []string, clips []db.TopicShot, sec func(string) float64) (out []ownPart) {
	left := 0.0
	for _, s := range lines {
		left += sec(s)
	}
	for i := 0; i < len(lines); {
		text, long := []string{lines[i]}, sec(lines[i])
		take, have := 0, 0.0
		for take < len(clips) && have < long*ownReserve {
			have += float64(clips[take].DurationMs) / 1000
			take++
		}
		limit := ownHostSec
		if have >= long*ownReserve {
			// The clips share the text, so the last of them is not left over.
			limit = min(have/ownReserve, max(left/float64(len(clips)-take+1), long))
			if len(clips) > 1 {
				limit = min(limit, max(ownSceneSec, left/float64(len(clips))))
			}
		} else {
			take = 0
		}
		for i++; i < len(lines) && long+sec(lines[i]) <= limit; i++ {
			long += sec(lines[i])
			text = append(text, lines[i])
		}
		left -= long
		out = append(out, ownPart{text: strings.Join(text, " "), sec: math.Round(long*10) / 10, clips: clips[:take:take]})
		clips = clips[take:]
	}
	return out
}

// tellOwn answers the real voice when it came out longer than the clips of the author: the host tells such a scene.
// Nothing is searched for on the internet. It returns the reason when there is no host either.
func (c *casting) tellOwn(hosted bool) string {
	for i := range c.sb.Scenes {
		if c.lasts(i) {
			continue
		}
		if !hosted {
			return "кліпів не вистачає на весь текст: додайте ще або ввімкніть ведучого"
		}
		sc := &c.sb.Scenes[i]
		sc.Show = hostShow(i, len(c.sb.Scenes))
		sc.Pick = sc.drawn()
		sc.Pick.Reason = "кліп коротший за озвучку, цю частину розповідає ведучий"
		c.sb.Style = staging.Mixed
	}
	c.sb.takePicks()
	return ""
}

// RenderOwn voices, draws and checks a saved text of an author. After a failure it goes on from the last finished
// part: the ready voice is read from its folder and a finished picture is only checked again.
func RenderOwn(ctx context.Context, o PassOptions, id string) error {
	return withLockedEngine(ctx, o, func(e *Engine, boot string) error {
		v, err := e.Store.GetVariantView(ctx, id)
		if err != nil {
			return err
		}
		if !IsOwnText(v.ScriptJSON) {
			return errors.New("цей текст написав не автор")
		}
		if err := e.wakeOwn(ctx, v); err != nil {
			return err
		}
		return e.renderOwn(ctx, boot, id)
	})
}

func (e *Engine) renderOwn(ctx context.Context, boot, id string) error {
	v, err := e.Store.GetVariantView(ctx, id)
	if err != nil {
		return err
	}
	if v.Status == string(models.VariantReviewBuffer) || v.Status == string(models.VariantReady) {
		return nil // it is finished: a second press costs nothing
	}
	if !v.StoryboardHold {
		_, err = e.renderOne(ctx, boot, id)
		return err
	}
	editor, err := OpenStory(ctx, e.Store, id)
	if err != nil {
		return err
	}
	plan, err := editor.Prepare(e.Root, editor.Edit)
	if err != nil {
		return err
	}
	_, err = e.renderEdit(ctx, boot, plan)
	return err
}

// wakeOwn returns a stopped video to the last finished part.
func (e *Engine) wakeOwn(ctx context.Context, v db.VariantView) error {
	switch models.VariantStatus(v.Status) {
	case models.VariantFailed, models.VariantQuarantine:
		_, err := e.Store.ManualRetry(ctx, "variant", v.ID, false, e.now())
		return err
	}
	return e.Store.ReleaseBackoff(ctx, v.ID, e.now())
}

// voiceAtHome keeps the words of an author on this PC when it has a voice for them, whoever starts the work: the
// wizard, a retry or the next pass. A brand with a voice service of its own choice is not changed.
func (e *Engine) voiceAtHome(v db.Variant) *Engine {
	if e.Config.TTSProvider != "auto" || !IsOwnText(v.ScriptJSON) || OwnVoice(e.Root, e.Config, v.Language) != "local" {
		return e
	}
	own := *e
	own.Config.TTSProvider = "local"
	return &own
}
