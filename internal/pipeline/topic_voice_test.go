package pipeline

import (
	"context"
	"testing"
)

func TestVoiceFallbackReportsOnlyActualRoute(t *testing.T) {
	for _, tt := range []struct {
		mode, engine string
		failedKokoro bool
		want         string
	}{
		{"edge", "edge-tts", false, ""},
		{"auto", "edge-tts", false, ""},
		{"local", "kokoro", false, ""},
		{"local", "piper", false, ""},
		{"auto", "piper", false, "Edge → Piper CPU"},
		{"auto", "kokoro", false, "Edge → Kokoro CPU"},
		{"auto", "piper", true, "Edge → Kokoro → Piper CPU"},
		{"local", "piper", true, "Kokoro → Piper CPU"},
	} {
		t.Run(tt.mode+"/"+tt.engine, func(t *testing.T) {
			var e Engine
			e.Config.TTSProvider = tt.mode
			var alerts []string
			e.alert = func(_ context.Context, kind, message string) {
				if kind != "tts" {
					t.Errorf("unexpected alert category %q", kind)
				}
				alerts = append(alerts, message)
			}
			var sum RunSummary
			e.reportVoiceFallback(context.Background(), "var_test", map[string]any{
				"engine": tt.engine, "kokoro_fallback": tt.failedKokoro, "fallbacks": []string{"private diagnostic"},
			}, &sum)
			if tt.want == "" {
				if len(alerts) != 0 || len(sum.Warnings) != 0 {
					t.Fatalf("unexpected fallback %v %v", alerts, sum.Warnings)
				}
				return
			}
			want := "TTS fallback: " + tt.want
			if len(alerts) != 1 || alerts[0] != want || len(sum.Warnings) != 1 || sum.Warnings[0] != want+" variant_id=var_test" {
				t.Fatalf("got %v %v, want %q", alerts, sum.Warnings, want)
			}
		})
	}
}
