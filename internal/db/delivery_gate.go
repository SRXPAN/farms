package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrEvidenceOld is a video whose sources have to be read again before it goes out.
var ErrEvidenceOld = errors.New("джерела цього ролика застаріли, їх треба перевірити перед доставкою")

// ErrNotApproved is a video whose check was made for another version or was never confirmed.
var ErrNotApproved = errors.New("файл або сценарій змінився після схвалення. Перевірте ролик ще раз")

// Delivery is the video as it is about to leave the farm.
type Delivery struct {
	VariantID string
	VideoPath string // the very file that is sent, absolute
	Platform  string
}

// CheckDelivery repeats, right before every export and every upload, what an approval cannot promise for later:
// the rights of the pictures, the age of the evidence and that the file is the one that was approved. A video without
// a genre has no decision, its file is compared with the technical check. A check made before the fingerprint was kept
// stops nothing.
func (s *Store) CheckDelivery(ctx context.Context, d Delivery, now time.Time) error {
	if err := s.CheckFootage(ctx, d.VariantID, d.Platform); err != nil {
		return err
	}
	raw, err := s.VideoResearch(ctx, d.VariantID)
	if err != nil {
		return err
	}
	if len(raw) > 0 {
		var proof struct {
			Kind  string `json:"kind"`
			Until string `json:"valid_until"`
		}
		if err := json.Unmarshal(raw, &proof); err != nil {
			return errors.New("пошкоджено докази відео")
		}
		if end, err := time.Parse(time.RFC3339, proof.Until); proof.Kind != "fiction" && (err != nil || !now.Before(end)) {
			return ErrEvidenceOld
		}
	}
	last, err := s.VideoDecision(ctx, d.VariantID)
	if err != nil {
		return err
	}
	if last == nil {
		var sum string
		if err := s.reader.QueryRowContext(ctx, `SELECT coalesce(iif(json_valid(qc_report),json_extract(qc_report,'$.video_sha256'),''),'')
 FROM variants WHERE id=?`, d.VariantID).Scan(&sum); err != nil {
			return err
		}
		return sameFile(d.VideoPath, sum)
	}
	script, evidence, err := s.VideoTexts(ctx, d.VariantID)
	if err != nil {
		return err
	}
	if last.Approval == "" || last.Script != script || last.Evidence != evidence {
		return ErrNotApproved
	}
	return sameFile(d.VideoPath, last.Video)
}

// sameFile compares a file with the checked one. Nothing to compare with means that the check could not read the file
// and a person took the responsibility, or that it is older than this comparison.
func sameFile(path, checked string) error {
	if checked == "" {
		return nil
	}
	if sum := FileSHA256(path); sum == "" {
		return errors.New("не вдалося прочитати файл ролика")
	} else if sum != checked {
		return ErrNotApproved
	}
	return nil
}

// ErrFactsChanged is a video that says what its sources no longer say. Only a new script helps.
var ErrFactsChanged = errors.New("факти змінилися, створіть новий сценарій за оновленим дослідженням")

// Refresh reads the sources of a video again and gives it the new evidence when every fact still stands.
type Refresh func(ctx context.Context, variantID string) error

// ClearDelivery is CheckDelivery that first tries to renew old evidence. Without an answer the video waits.
func (s *Store) ClearDelivery(ctx context.Context, d Delivery, now func() time.Time, refresh Refresh) error {
	err := s.CheckDelivery(ctx, d, now())
	if refresh == nil || !errors.Is(err, ErrEvidenceOld) {
		return err
	}
	if rErr := refresh(ctx, d.VariantID); errors.Is(rErr, ErrFactsChanged) {
		return rErr
	} else if rErr != nil {
		return fmt.Errorf("%w. %w", ErrEvidenceOld, rErr)
	}
	return s.CheckDelivery(ctx, d, now())
}
