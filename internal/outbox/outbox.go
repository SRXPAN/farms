// Package outbox exports validated video variants into manual_outbox packages with strict secret-free metadata.
package outbox

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/audioassets"
	"farms/internal/db"
	"farms/internal/models"
)

// PackageMeta is the strict secret-free whitelist written to outbox/.../meta.json.
type PackageMeta struct {
	PublicationID      string  `json:"publication_id"`
	VariantID          string  `json:"variant_id"`
	BrandID            string  `json:"brand_id"`
	BrandName          string  `json:"brand_name"`
	AccountID          string  `json:"account_id"`
	Platform           string  `json:"platform"`
	Handle             string  `json:"handle"`
	ScheduledAtUTC     string  `json:"scheduled_at_utc"`
	RecommendedLocalAt string  `json:"recommended_local_at"`
	TargetTimezone     string  `json:"target_timezone"`
	CTAMode            string  `json:"cta_mode"`
	CTAText            string  `json:"cta_text"`
	OfferURL           string  `json:"offer_url"`
	DurationSec        float64 `json:"duration_sec"`
}

// PackageDir resolves outbox/{date}/{account_id}/{publication_id} using the brand's target_timezone.
func PackageDir(rootDir string, pub db.PublicationDetail) (pkgDir, dateStr, localAt string, err error) {
	if !models.IsValidSafeID(pub.AccountID) || !models.IsValidSafeID(pub.ID) {
		return "", "", "", fmt.Errorf("небезпечні ID для шляху outbox (%q, %q)", pub.AccountID, pub.ID)
	}
	tzName := strings.TrimSpace(pub.TargetTimezone)
	if tzName == "" {
		tzName = "UTC"
	}
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		loc = time.UTC
	}
	sched, err := db.ParseTime(pub.ScheduledAt)
	if err != nil {
		sched = time.Now().UTC()
	}
	localTime := sched.In(loc)
	dateStr = localTime.Format("2006-01-02")
	localAt = localTime.Format("2006-01-02 15:04 MST")
	pkgDir = filepath.Join(rootDir, "outbox", dateStr, pub.AccountID, pub.ID)
	return pkgDir, dateStr, localAt, nil
}

// ExportPackage atomically exports video.mp4, optional cover.jpg, caption.txt, subs.srt/subs.vtt and meta.json.
func ExportPackage(rootDir string, pub db.PublicationDetail, dryRun bool) (string, error) {
	pkgDir, _, localAt, err := PackageDir(rootDir, pub)
	if err != nil {
		return "", err
	}
	if err := audioassets.Check(rootDir, pub.RenderManifest, pub.Platform); err != nil {
		return "", err
	}
	if dryRun {
		return pkgDir, nil
	}
	if strings.TrimSpace(pub.VideoPath) == "" {
		return "", fmt.Errorf("відсутній video_path для варіанта %s", pub.VariantID)
	}
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		return "", err
	}

	if err := copyFileAtomic(pub.VideoPath, filepath.Join(pkgDir, "video.mp4")); err != nil {
		return "", fmt.Errorf("копіювання video.mp4: %w", err)
	}
	if strings.TrimSpace(pub.CoverPath) != "" {
		if info, statErr := os.Stat(pub.CoverPath); statErr == nil && !info.IsDir() && info.Size() > 0 {
			if err := copyFileAtomic(pub.CoverPath, filepath.Join(pkgDir, "cover.jpg")); err != nil {
				return "", fmt.Errorf("копіювання cover.jpg: %w", err)
			}
		}
	}

	if err := writeBytesAtomic(filepath.Join(pkgDir, "caption.txt"), []byte(pub.CaptionText+"\n")); err != nil {
		return "", err
	}
	// Speech captions next to the video for platforms and editors that take SRT/VTT.
	if raw, err := os.ReadFile(filepath.Join(filepath.Dir(pub.VideoPath), "subs.ass")); err == nil {
		if srt := SRT(string(raw), pub.DurationSec); srt != "" {
			if err := writeBytesAtomic(filepath.Join(pkgDir, "subs.srt"), []byte(srt)); err != nil {
				return "", err
			}
			if err := writeBytesAtomic(filepath.Join(pkgDir, "subs.vtt"), []byte(VTT(string(raw), pub.DurationSec))); err != nil {
				return "", err
			}
		}
	}

	meta := PackageMeta{
		PublicationID:      pub.ID,
		VariantID:          pub.VariantID,
		BrandID:            pub.BrandID,
		BrandName:          pub.BrandName,
		AccountID:          pub.AccountID,
		Platform:           pub.Platform,
		Handle:             pub.Handle,
		ScheduledAtUTC:     pub.ScheduledAt,
		RecommendedLocalAt: localAt,
		TargetTimezone:     pub.TargetTimezone,
		CTAMode:            pub.CTAMode,
		CTAText:            pub.CTAText,
		OfferURL:           pub.OfferURL,
		DurationSec:        pub.DurationSec,
	}
	rawMeta, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", err
	}
	if err := writeBytesAtomic(filepath.Join(pkgDir, "meta.json"), append(rawMeta, '\n')); err != nil {
		return "", err
	}
	return pkgDir, nil
}

func writeBytesAtomic(destPath string, data []byte) error {
	part := destPath + ".part"
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(part)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, destPath)
}

func copyFileAtomic(srcPath, destPath string) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	part := destPath + ".part"
	dst, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(part)
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(part)
		return err
	}
	if err := dst.Close(); err != nil {
		_ = os.Remove(part)
		return err
	}
	return os.Rename(part, destPath)
}
