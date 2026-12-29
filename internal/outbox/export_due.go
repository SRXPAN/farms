package outbox

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"farms/internal/db"
	"farms/internal/models"
)

// DueResult summarizes one isolated export pass over SCHEDULED manual_outbox publications.
type DueResult struct {
	Exported int `json:"exported"`
	Failed   int `json:"failed"`
	// Held counts packages the channel isolation guard kept back (banned channel, burned proxy) or
	// sent to manual review (another brand, language or target list). They are not failures.
	Held   int      `json:"held,omitempty"`
	Errors []string `json:"errors,omitempty"`
}

// ExportDue exports every SCHEDULED manual_outbox package. A broken package (missing video,
// unsafe IDs, disk error) never aborts the pass: it is logged, moved to FAILED (INVALID_MEDIA)
// and the remaining packages are still exported. Only a failure to read the queue is returned.
func ExportDue(
	ctx context.Context,
	store *db.Store,
	rootDir string,
	dryRun bool,
	now func() time.Time,
	logger *slog.Logger,
) (DueResult, error) {
	return ExportDueFor(ctx, store, rootDir, dryRun, now, logger, nil, nil)
}

// ExportDueFor is ExportDue limited to the publications accepted by keep (nil = all); targeted
// runs use it so a Topics «Generate» exports only its own packages. refresh renews the evidence of a video that
// waited too long, without it such a video stays in the queue.
func ExportDueFor(
	ctx context.Context,
	store *db.Store,
	rootDir string,
	dryRun bool,
	now func() time.Time,
	logger *slog.Logger,
	keep func(db.PublicationDetail) bool,
	refresh db.Refresh,
) (DueResult, error) {
	var res DueResult
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}
	due, err := store.ListOutboxPublications(ctx, string(models.PubScheduled))
	if err != nil {
		return res, err
	}
	for _, pub := range due {
		if keep != nil && !keep(pub) {
			continue
		}
		// Dry runs only read the verdict; a real pass journals holds and moves rejects to review.
		verdict, gErr := store.PublicationGuard(ctx, pub.ID, now(), !dryRun)
		if gErr != nil {
			res.Failed++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: перевірка каналу: %v", pub.ID, gErr))
			logWarn(logger, "перевірка каналу перед експортом не вдалася", "pub_id", pub.ID, "err", gErr)
			continue
		}
		if !verdict.Allow {
			res.Held++
			logWarn(logger, "пакет outbox притримано перевіркою каналу", "pub_id", pub.ID, "reason", verdict.Reason)
			continue
		}
		if dryRun {
			refresh = nil
		}
		// Since the approval the rights may be withdrawn, the news may be old and the file may be another one.
		eErr := store.ClearDelivery(ctx, db.Delivery{VariantID: pub.VariantID, VideoPath: pub.VideoPath, Platform: pub.Platform}, now, refresh)
		if errors.Is(eErr, db.ErrEvidenceOld) { // the sources may answer later, the package waits for them
			res.Held++
			logWarn(logger, "пакет outbox чекає на перевірку джерел", "pub_id", pub.ID, "reason", eErr)
			continue
		}
		pkgDir := ""
		if eErr == nil {
			pkgDir, eErr = ExportPackage(rootDir, pub, dryRun)
		}
		if eErr == nil && !dryRun {
			// The provenance of every shot travels with the package (OSS #7); a failure is not fatal.
			if pErr := WritePassport(ctx, store, rootDir, pkgDir, pub.VariantID); pErr != nil {
				logWarn(logger, "паспорт ролика не записано", "pub_id", pub.ID, "err", pErr)
			}
		}
		if eErr != nil {
			res.recordFailure(ctx, store, pub.ID, eErr, dryRun, now, logger)
			continue
		}
		if !dryRun {
			if mErr := store.MarkPublicationExported(ctx, pub.Publication, now()); errors.Is(mErr, db.ErrPlanChanged) {
				_ = os.RemoveAll(pkgDir) // the folder of the old plan. The next pass makes one for the new plan
				res.Held++
				logWarn(logger, "план публікації змінили під час експорту, пакет буде зібрано знову", "pub_id", pub.ID)
				continue
			} else if mErr != nil {
				res.Failed++
				res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", pub.ID, mErr))
				logWarn(logger, "не вдалося позначити публікацію EXPORTED", "pub_id", pub.ID, "err", mErr)
				continue
			}
		}
		res.Exported++
	}
	return res, nil
}

func (r *DueResult) recordFailure(
	ctx context.Context,
	store *db.Store,
	pubID string,
	cause error,
	dryRun bool,
	now func() time.Time,
	logger *slog.Logger,
) {
	r.Failed++
	r.Errors = append(r.Errors, fmt.Sprintf("%s: %v", pubID, cause))
	logWarn(logger, "пакет outbox пропущено через помилку експорту", "pub_id", pubID, "err", cause)
	if dryRun {
		return
	}
	if _, fErr := store.RecordFailure(
		ctx, db.TablePublications, pubID, string(models.PubScheduled),
		models.CoreErrInvalidMedia, cause.Error(), now(),
	); fErr != nil {
		r.Errors = append(r.Errors, fmt.Sprintf("%s: не вдалося перевести у FAILED: %v", pubID, fErr))
		logWarn(logger, "не вдалося перевести публікацію у FAILED", "pub_id", pubID, "err", fErr)
	}
}

func logWarn(logger *slog.Logger, msg string, args ...any) {
	if logger != nil {
		logger.Warn(msg, args...)
	}
}
