package qc

import (
	"context"
	"strings"
	"testing"
)

func TestHintsFlagBlurryOpeningAndVoiceGaps(t *testing.T) {
	blur := map[string]string{"0.00": "8.9", "14.25": "4.1"}
	run := func(_ context.Context, _ string, args ...string) (string, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "blurdetect") {
			return "[Parsed_blurdetect_0 @ 0] blur mean: " + blur[args[3]] + "\n", nil
		}
		// A planned lead-in at 0.1 s is ignored; a dropout at 7.2 s mid-video is reported.
		return "silence_start: 0.1\nsilence_end: 0.9 | silence_duration: 0.8\n" +
			"silence_start: 7.2\nsilence_end: 9.1 | silence_duration: 1.9\n", nil
	}
	r := Report{DurationSec: 30}
	AddHints(context.Background(), run, &r, "video.mp4", "voice.wav", 300)
	if len(r.Hints) != 2 || r.Hints[0].OK || r.Hints[1].OK || !strings.Contains(r.Hints[1].Detail, "1.9 с на 7.2 с") ||
		strings.Contains(r.Hints[1].Detail, "0.8 с на") {
		t.Fatalf("%+v", r.Hints)
	}
	if r.Status() != "PASSED" {
		t.Fatal("hints must never fail QC")
	}
	blur["0.00"] = "4.5"
	sharp := Report{DurationSec: 30}
	AddHints(context.Background(), run, &sharp, "video.mp4", "", 300)
	if len(sharp.Hints) != 1 || !sharp.Hints[0].OK {
		t.Fatalf("a sharp opening and no voice file give one passing hint: %+v", sharp.Hints)
	}
}
