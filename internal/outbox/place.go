package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"farms/internal/db"
	"farms/internal/models"
)

// Move keeps the ready folder of a post findable: its place in the outbox is the date of the post. The files are the
// same, only the time inside is written anew. A folder that a person has already taken away is not missed.
func Move(root string, pub db.PublicationDetail, scheduledAt string) error {
	from, _, _, err := PackageDir(root, pub)
	if err != nil {
		return err
	}
	return settle(root, from, pub, scheduledAt)
}

func settle(root, from string, pub db.PublicationDetail, scheduledAt string) error {
	pub.ScheduledAt = scheduledAt
	to, _, local, err := PackageDir(root, pub)
	if err != nil {
		return err
	}
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if from != to {
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	if err := retime(to, scheduledAt, local); err != nil {
		if from != to {
			_ = os.Rename(to, from)
		}
		return err
	}
	return nil
}

func retime(dir, at, local string) error {
	path := filepath.Join(dir, "meta.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var meta PackageMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return err
	}
	if meta.ScheduledAtUTC == at && meta.RecommendedLocalAt == local {
		return nil
	}
	meta.ScheduledAtUTC, meta.RecommendedLocalAt = at, local
	if raw, err = json.MarshalIndent(meta, "", "  "); err != nil {
		return err
	}
	return writeBytesAtomic(path, append(raw, '\n'))
}

// Recover brings the folders back to the plan. The program may be cut off between the folder and the row of the base:
// then the folder of a post lies at the date that was never saved.
func Recover(ctx context.Context, store *db.Store, root string) error {
	ready, err := store.ListOutboxPublications(ctx, string(models.PubExported))
	if err != nil {
		return err
	}
	var problems []error
	for _, pub := range ready {
		at, _, _, err := PackageDir(root, pub)
		if err != nil {
			continue
		}
		if _, err := os.Stat(at); errors.Is(err, os.ErrNotExist) {
			found, _ := filepath.Glob(filepath.Join(root, "outbox", "*", pub.AccountID, pub.ID))
			if len(found) != 1 {
				continue // a person has taken the folder, or it is not clear which one is right
			}
			at = found[0]
		}
		if err := settle(root, at, pub, pub.ScheduledAt); err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", pub.ID, err))
		}
	}
	return errors.Join(problems...)
}
