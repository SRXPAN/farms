package pipeline

import (
	"context"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

// QueueView counts what one pass would take into work now.
type QueueView struct {
	Sources int `json:"sources"` // donor videos to load, to transcribe or to cut
	Videos  int `json:"videos"`  // videos waiting for a script, a montage or a check
	Folders int `json:"folders"` // posts of the plan whose folders are not ready yet
}

// PreviewQueue reads the same lists with the same limits as the pass itself and changes nothing.
func PreviewQueue(ctx context.Context, store *db.Store, brand string, now time.Time) (view QueueView, err error) {
	e := Engine{Store: store, brand: brand}
	if e.subscriptions, err = store.Subscriptions(ctx); err != nil {
		return view, err
	}
	busy := map[string]bool{}
	for _, status := range []models.SourceStatus{models.SourcePending, models.SourceTriaged} {
		list, err := store.ListReadySourcesByStatus(ctx, string(status), now)
		if err != nil {
			return view, err
		}
		for _, src := range list {
			busy[src.ID] = e.sourceInScope(src.ID)
		}
	}
	clips, err := store.ListClipsByStatus(ctx, string(models.ClipPending), now)
	if err != nil {
		return view, err
	}
	for _, c := range clips {
		busy[c.SourceID] = e.sourceInScope(c.SourceID)
	}
	for _, wanted := range busy {
		if wanted {
			view.Sources++
		}
	}
	for _, status := range []models.VariantStatus{models.VariantPending, models.VariantMutated, models.VariantRendered} {
		list, err := store.ListVariantsByStatus(ctx, string(status), now)
		if err != nil {
			return view, err
		}
		for _, v := range list {
			if e.inScope(v.ID, v.BrandID) {
				view.Videos++
			}
		}
	}
	posts, err := store.ListOutboxPublications(ctx, string(models.PubScheduled))
	for _, p := range posts {
		if e.inScope(p.VariantID, p.BrandID) {
			view.Folders++
		}
	}
	return view, err
}
