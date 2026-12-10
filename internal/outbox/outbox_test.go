package outbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/db"
)

func TestExportPackageDryRunAndStrictWhitelist(t *testing.T) {
	root := t.TempDir()
	vid := filepath.Join(root, "rendered.mp4")
	cov := filepath.Join(root, "cover.jpg")
	_ = os.WriteFile(vid, []byte("mp4-data"), 0o644)
	_ = os.WriteFile(cov, []byte("jpg-data"), 0o644)

	pub := db.PublicationDetail{
		Publication: db.Publication{
			ID:          "pub_1001",
			VariantID:   "var_1001",
			AccountID:   "acc_uk_yt",
			Platform:    "youtube",
			CaptionText: "Заголовок відео #shorts",
			ScheduledAt: "2026-12-09T23:30:00.000Z", // 2026-12-10 01:30 EET in Europe/Kyiv
		},
		BrandID:        "brand_uk",
		BrandName:      "UK Tech",
		TargetTimezone: "Europe/Kyiv",
		OfferURL:       "https://go.example.com/offer",
		CTAMode:        "search_phrase",
		CTAText:        "Шукай UK Tech у біо",
		Handle:         "@uktech",
		ExecutionMode:  "manual_outbox",
		VideoPath:      vid,
		CoverPath:      cov,
		DurationSec:    34.5,
	}

	dryDir, err := ExportPackage(root, pub, true)
	if err != nil {
		t.Fatalf("dryRun failed: %v", err)
	}
	if !strings.Contains(filepath.ToSlash(dryDir), "outbox/2026-12-10/acc_uk_yt/pub_1001") {
		t.Fatalf("unexpected local timezone date path: %s", dryDir)
	}
	if _, statErr := os.Stat(dryDir); !os.IsNotExist(statErr) {
		t.Fatalf("dryRun must not create directories on disk")
	}

	pkgDir, err := ExportPackage(root, pub, false)
	if err != nil {
		t.Fatalf("ExportPackage failed: %v", err)
	}
	for _, f := range []string{"video.mp4", "cover.jpg", "caption.txt", "meta.json"} {
		if _, err := os.Stat(filepath.Join(pkgDir, f)); err != nil {
			t.Errorf("missing expected outbox file %s: %v", f, err)
		}
	}
	metaBytes, _ := os.ReadFile(filepath.Join(pkgDir, "meta.json"))
	metaStr := strings.ToLower(string(metaBytes))
	for _, forbidden := range []string{"proxy", "secret", "password", "token"} {
		if strings.Contains(metaStr, forbidden) {
			t.Fatalf("forbidden field %q leaked in meta.json: %s", forbidden, metaStr)
		}
	}
}
