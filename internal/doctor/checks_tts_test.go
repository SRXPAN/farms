package doctor

import (
	"context"
	"os"
	"testing"
)

func TestLiveTTS(t *testing.T) {
	if os.Getenv("FARMS_TTS_SMOKE") != "1" {
		t.Skip("opt-in external TTS service")
	}
	for _, c := range checkTTS(context.Background(), DefaultDeps(), "../..", "auto") {
		t.Log(c.Name, c.Status, c.Detail)
		if c.Status != StatusOK {
			t.Fail()
		}
	}
}

func TestTTSModes(t *testing.T) {
	for mode, want := range map[string]int{"edge": 4, "local": 4, "auto": 8} {
		d := Deps{ProbeTTS: func(ctx context.Context, root, provider, lang string) (string, error) {
			if mode != "auto" && mode != provider {
				t.Fatalf("unexpected %s in %s", provider, mode)
			}
			return "", os.ErrNotExist
		}}
		checks := checkTTS(context.Background(), d, ".", mode)
		if len(checks) != want || !HasFailures(checks) {
			t.Fatalf("%s: %+v", mode, checks)
		}
		if mode == "auto" && checks[0].Status != StatusWARN {
			t.Fatal("edge outage must warn in auto")
		}
	}
}
