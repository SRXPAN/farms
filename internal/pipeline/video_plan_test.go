package pipeline

import (
	"strings"
	"testing"

	"farms/internal/db"
)

func TestVideoPlanRuleYouTubeShortsGuard(t *testing.T) {
	ytWithText := videoPlan{
		cta:  db.VideoCTA{Applied: true, Platform: "youtube"},
		mode: "bio_link",
		text: "Check out our guide",
	}.rule()
	if !strings.Contains(ytWithText, "channel bio/profile header") {
		t.Fatalf("expected channel bio/profile header guidance for YouTube, got: %s", ytWithText)
	}
	if !strings.Contains(ytWithText, "never mention URLs in the description") {
		t.Fatalf("expected no-URL-in-description guard for YouTube, got: %s", ytWithText)
	}
	if !strings.Contains(ytWithText, `"Check out our guide"`) || !strings.Contains(ytWithText, "(mode: bio_link)") {
		t.Fatalf("expected CTA text and mode in YouTube rule, got: %s", ytWithText)
	}

	ytNoText := videoPlan{
		cta:  db.VideoCTA{Applied: true, Platform: "youtube"},
		mode: "bio_link",
	}.rule()
	if !strings.Contains(ytNoText, "channel bio/profile header") || !strings.Contains(ytNoText, "never mention URLs") {
		t.Fatalf("expected channel bio/profile header guard for empty-text YouTube CTA, got: %s", ytNoText)
	}

	ttWithText := videoPlan{
		cta:  db.VideoCTA{Applied: true, Platform: "tiktok"},
		mode: "bio_link",
		text: "Check out our guide",
	}.rule()
	if strings.Contains(ttWithText, "channel bio/profile header") {
		t.Fatalf("non-YouTube rule should keep standard CTA rule, got: %s", ttWithText)
	}
	if !strings.Contains(ttWithText, `end with a natural call to action: "Check out our guide" (mode: bio_link)`) {
		t.Fatalf("unexpected non-YouTube CTA rule: %s", ttWithText)
	}

	organic := videoPlan{
		cta:  db.VideoCTA{Applied: false, Platform: "youtube"},
		mode: "bio_link",
		text: "Check out our guide",
	}.rule()
	if !strings.HasPrefix(organic, "none. This is an organic video:") {
		t.Fatalf("expected organic rule when CTA not applied, got: %s", organic)
	}
}
