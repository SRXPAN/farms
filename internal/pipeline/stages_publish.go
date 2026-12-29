package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/outbox"
	"farms/internal/tracker"
)

// maxBrandsPerSourcePerDay caps how many variants of one donor may be scheduled per day
// (Staggered Drip-Feed: a donor's variants are spread over several days).
const maxBrandsPerSourcePerDay = 2

// PostFor writes the post of one video for one channel: the caption with the credits of its footage and the
// tracked link. Nothing is saved, the caller gives it a time.
func PostFor(ctx context.Context, cfg config.Config, store *db.Store, v db.Variant, acc db.PublisherAccount) (db.Publication, error) {
	e := &Engine{Config: cfg, Store: store}
	tracking, offer, resolved, err := e.trackingOf(ctx, v)
	if err != nil {
		return db.Publication{}, err
	}
	return e.postFor(ctx, v, acc, tracking, offer, resolved)
}

// ExportPosts prepares the manual packages of exactly these posts.
func ExportPosts(ctx context.Context, root string, cfg config.Config, store *db.Store, logger *slog.Logger, ids []string) (outbox.DueResult, error) {
	e := &Engine{Root: root, Config: cfg, Store: store, Logger: logger}
	if err := e.checkSpace(ctx); err != nil {
		return outbox.DueResult{}, err
	}
	keep := func(p db.PublicationDetail) bool { return slices.Contains(ids, p.ID) }
	return outbox.ExportDueFor(ctx, store, root, false, e.now, logger, keep, e.refreshEvidence)
}

func (e *Engine) trackingOf(ctx context.Context, v db.Variant) (tracking tracker.Client, offer, resolved string, err error) {
	if tracking, err = tracker.New(e.Config); err != nil {
		return tracking, "", "", fmt.Errorf("налаштування трекера: %w", err)
	}
	if tracking.Origin != "" {
		if offer, resolved, err = e.Store.VariantOffer(ctx, v.ID); err != nil {
			return tracking, "", "", fmt.Errorf("не вдалося прочитати офер: %w", err)
		}
	}
	return tracking, offer, resolved, nil
}

func (e *Engine) postFor(ctx context.Context, v db.Variant, acc db.PublisherAccount, tracking tracker.Client, offer, resolved string) (db.Publication, error) {
	var written captionLLMOutput
	_ = json.Unmarshal([]byte(v.ScriptJSON), &written)
	caption, err := e.withCredits(ctx, v, written.CaptionText)
	if err != nil {
		return db.Publication{}, fmt.Errorf("не вдалося прочитати права на кадри: %w", err)
	}
	pub := db.Publication{VariantID: v.ID, AccountID: acc.ID, Platform: acc.Platform, CaptionText: caption}
	if err := tracking.Attach(&pub, v.BrandID, offer, resolved); err != nil {
		return db.Publication{}, fmt.Errorf("не вдалося прив'язати офер: %w", err)
	}
	return pub, nil
}

// scheduleAndExportReady creates manual_outbox publications for READY variants that are not
// queued yet, unless the planning belongs to a person, then exports due packages. Scheduling and export errors are isolated per item.
func (e *Engine) scheduleAndExportReady(ctx context.Context, sum *RunSummary) error {
	vars, err := e.Store.ListVariantsByStatus(ctx, string(models.VariantReady), e.now())
	if err != nil {
		return err
	}
	if e.noPlan {
		vars = nil
	}
	ranks := make(map[string][]db.Variant) // source_id -> variants of that donor (created_at order)
	for _, v := range vars {
		if !e.inScope(v.ID, v.BrandID) {
			continue
		}
		if err := e.checkSpace(ctx); err != nil {
			return err
		}
		e.scheduleVariant(ctx, v, ranks, sum)
	}

	if err := e.checkSpace(ctx); err != nil {
		return err
	}
	var keep func(db.PublicationDetail) bool
	if e.scope != nil || e.brand != "" { // targeted run: export only the packages of its own variants
		keep = func(p db.PublicationDetail) bool { return e.inScope(p.VariantID, p.BrandID) }
	}
	res, err := outbox.ExportDueFor(ctx, e.Store, e.Root, false, e.now, e.Logger, keep, e.refreshEvidence)
	if err != nil {
		return err
	}
	sum.PublicationsExported += res.Exported
	sum.PublicationsFailed += res.Failed
	sum.Warnings = append(sum.Warnings, res.Errors...)
	return nil
}

func (e *Engine) scheduleVariant(ctx context.Context, v db.Variant, cache map[string][]db.Variant, sum *RunSummary) {
	accounts, err := e.Store.PublisherAccounts(ctx, v.BrandID)
	if err != nil {
		e.warn(sum, "не вдалося прочитати акаунти бренду", "variant_id", v.ID, "err", err)
		return
	}
	tracking, offer, resolved, err := e.trackingOf(ctx, v)
	if err != nil {
		e.warn(sum, "офер відео недоступний", "variant_id", v.ID, "err", err)
		return
	}
	destinations, err := e.Store.GeoDestinations(ctx, v.ID)
	if err != nil {
		e.warn(sum, "не вдалося перевірити регіон каналу", "variant_id", v.ID, "err", err)
		return
	}
	rank := -1
	platIdx := 0
	for _, acc := range accounts {
		if !slices.Contains(destinations, acc.ID) {
			continue
		}
		modeOK := acc.ExecutionMode == "manual_outbox" || acc.ExecutionMode == "official_api" || acc.Mode == "camoufox" || acc.Mode == "adb_android"
		if !modeOK {
			continue
		}
		wp := orchestrator.EffectiveWarmup(acc.AccountStatus, acc.WarmupStartedAt, acc.WarmupDays, acc.MaxPostsPerDay, e.now())
		if !wp.Allowed {
			continue
		}
		if wp.ShouldGraduate {
			_ = e.Store.GraduateWarmupAccount(ctx, acc.ID, e.now())
		}
		queued, qErr := e.Store.HasActivePublicationForAccount(ctx, v.ID, acc.ID)
		if qErr != nil {
			e.warn(sum, "помилка перевірки черги публікацій", "variant_id", v.ID, "err", qErr)
			continue
		}
		if queued {
			platIdx++
			continue
		}
		if rank < 0 {
			if rank, err = e.rankInSource(ctx, v, cache); err != nil {
				e.warn(sum, "не вдалося визначити порядок варіанта в донорі", "variant_id", v.ID, "err", err)
				return
			}
		}
		slots, slotsErr := e.Store.ChannelSlots(ctx, acc.ID)
		if slotsErr != nil {
			e.warn(sum, "не вдалося прочитати розклад каналу", "account_id", acc.ID, "err", slotsErr)
			continue
		}
		sched, sErr := slots.Free(orchestrator.ScheduleInput{
			BrandOrderIndex: rank, PlatformOrderIndex: platIdx, MaxBrandsPerDay: maxBrandsPerSourcePerDay,
			JitterMin: e.Config.JitterMinMinutes, JitterMax: e.Config.JitterMaxMinutes,
		}, e.now())
		if sErr != nil {
			e.warn(sum, "слот розкладу не знайдено, варіант лишається READY", "variant_id", v.ID, "account_id", acc.ID, "err", sErr)
			continue
		}
		pub, err := e.postFor(ctx, v, acc, tracking, offer, resolved)
		if err != nil {
			e.warn(sum, "не вдалося скласти публікацію", "variant_id", v.ID, "err", err)
			continue
		}
		pub.ScheduledAt = db.FormatTime(sched)
		if _, _, cErr := e.Store.ScheduleReadyPublication(ctx, pub, v, e.now()); cErr != nil {
			e.warn(sum, "не вдалося створити публікацію", "variant_id", v.ID, "account_id", acc.ID, "err", cErr)
			continue
		}
		platIdx++
	}
}

// rankInSource returns the order of v among the variants of its own donor (not among all READY
// variants in the database), so the Drip-Feed offset never grows with the total farm size.
func (e *Engine) rankInSource(ctx context.Context, v db.Variant, cache map[string][]db.Variant) (int, error) {
	// Every video of a topic is new material from one endless synthetic source. Its lifetime order
	// would push the 60th video a month ahead, so only the daily limit of the account applies.
	if v.RecipeID == db.TopicRecipeID {
		return 0, nil
	}
	clip, err := e.Store.GetClip(ctx, v.ClipID)
	if err != nil {
		return 0, err
	}
	list, ok := cache[clip.SourceID]
	if !ok {
		if list, err = e.Store.ListVariantsBySource(ctx, clip.SourceID); err != nil {
			return 0, err
		}
		cache[clip.SourceID] = list
	}
	if r := variantRankInSource(list, v.ID); r >= 0 {
		return r, nil
	}
	return 0, nil
}

// maxCaption is the shortest limit of the platforms the farm publishes to.
const maxCaption = 2200

// withCredits adds the credits the licences of the footage ask for. They are never cut off: a long text
// gives way to them.
func (e *Engine) withCredits(ctx context.Context, v db.Variant, caption string) (string, error) {
	credits, err := e.Store.FootageCredits(ctx, v.ID)
	if err != nil || len(credits) == 0 {
		return caption, err
	}
	word := "Footage"
	if strings.HasPrefix(strings.ToLower(v.Language), "uk") {
		word = "Кадри"
	}
	tail := "\n\n" + word + ": " + strings.Join(credits, "; ")
	room := maxCaption - len([]rune(tail))
	if room < 0 {
		return "", errors.New("перелік авторів кадрів довший за підпис")
	}
	if text := []rune(caption); len(text) > room {
		caption = strings.TrimSpace(string(text[:room]))
	}
	return caption + tail, nil
}
