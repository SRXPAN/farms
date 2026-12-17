package pipeline

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"farms/internal/db"
)

func TestIsDuplicateAngle(t *testing.T) {
	cases := []struct {
		name      string
		used      db.TopicAngle
		candTitle string
		candHook  string
		wantDup   bool
	}{
		{
			name:      "exact title after stopword stripping",
			used:      db.TopicAngle{AngleTitle: "Why the secret economy in GTA 6 works"},
			candTitle: "How secret economy GTA 6 works",
			wantDup:   true,
		},
		{
			name:      "reordered content words in title",
			used:      db.TopicAngle{AngleTitle: "Vice City underground economy secrets"},
			candTitle: "Secrets of underground economy in Vice City",
			wantDup:   true,
		},
		{
			name:      "ukrainian stopword normalization",
			used:      db.TopicAngle{AngleTitle: "Про нову карту у грі та економіку"},
			candTitle: "Нову карту грі економіку",
			wantDup:   true,
		},
		{
			name:      "german polish spanish stopwords stripped",
			used:      db.TopicAngle{AngleTitle: "Der neue Wirtschaft und Karte mit Details"},
			candTitle: "El neue Wirtschaft la Karte por Details",
			wantDup:   true,
		},
		{
			name:      "short two-char content retained when fewer than two long words",
			used:      db.TopicAngle{AngleTitle: "Why AI"},
			candTitle: "AI",
			wantDup:   true,
		},
		{
			name:      "distinct numbered titles allowed",
			used:      db.TopicAngle{AngleTitle: "Angle 1", HookSummary: "why Angle 1"},
			candTitle: "Angle 2",
			candHook:  "why Angle 2",
			wantDup:   false,
		},
		{
			name:      "paraphrased hook summary blocked",
			used:      db.TopicAngle{AngleTitle: "Police AI", HookSummary: "How smart roadblocks trap fleeing players across highways"},
			candTitle: "Wanted System",
			candHook:  "Why smart roadblocks trap fleeing players on highways",
			wantDup:   true,
		},
		{
			name:      "cross title+hook paraphrase blocked",
			used:      db.TopicAngle{AngleTitle: "NPC daily routines", HookSummary: "Characters commute to real jobs on full schedules in Vice City"},
			candTitle: "Characters commute to real jobs",
			candHook:  "Full NPC daily routines and schedules across Vice City",
			wantDup:   true,
		},
		{
			name:      "tiny generic hook ignored",
			used:      db.TopicAngle{AngleTitle: "Map Size", HookSummary: "why"},
			candTitle: "Weather Physics",
			candHook:  "why",
			wantDup:   false,
		},
		{
			name:      "genuinely distinct angles sharing topic entity allowed",
			used:      db.TopicAngle{AngleTitle: "GTA 6 Vice City map scale", HookSummary: "Exploring every district along the coastal highway"},
			candTitle: "GTA 6 Vice City dynamic weather",
			candHook:  "Hurricanes and flooding reshape streets during missions",
			wantDup:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := isDuplicateAngle(tc.used, tc.candTitle, tc.candHook)
			if got != tc.wantDup {
				t.Fatalf("isDuplicateAngle(%+v, %q, %q) = %v, want %v", tc.used, tc.candTitle, tc.candHook, got, tc.wantDup)
			}
		})
	}
}

func TestStoryMemoryTruncation(t *testing.T) {
	if got := storyMemory(nil, ""); got != "none" {
		t.Fatalf("empty angles without feedback = %q, want %q", got, "none")
	}

	angles := make([]db.TopicAngle, 120)
	for i := range angles {
		angles[i] = db.TopicAngle{
			AngleTitle:  fmt.Sprintf("Кут_%03d_%s", i, strings.Repeat("а", 240)),
			HookSummary: strings.Repeat("тест_", 80),
		}
	}
	feedback := strings.Repeat("фідбек_", 200)
	mem := storyMemory(angles, feedback)

	if len(mem) > memoryBytes {
		t.Fatalf("storyMemory exceeded memoryBytes: %d > %d", len(mem), memoryBytes)
	}
	if !utf8.ValidString(mem) {
		t.Fatal("storyMemory produced invalid UTF-8 after truncation")
	}
	if !strings.Contains(mem, "Кут_119_") {
		t.Fatalf("storyMemory must keep most recent angle, got:\n%s", mem)
	}
	if strings.Contains(mem, "Кут_000_") {
		t.Fatal("storyMemory must truncate oldest angles when budget is exceeded")
	}
	firstLine := strings.SplitN(mem, "\n", 2)[0]
	if len(firstLine) > 600 {
		t.Fatalf("feedback line exceeded 600-byte clip: %d", len(firstLine))
	}
}
