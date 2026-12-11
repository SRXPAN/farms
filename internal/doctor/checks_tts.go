package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

var samples = map[string]string{
	"en-US": "The morning sun lights up the quiet city.",
	"uk-UA": "Ранкове сонце освітлює тихе місто.",
	"pl-PL": "Dzień dobry, jak się masz?",
	"es-ES": "Buenos días, ¿cómo estás?",
}

func checkTTS(ctx context.Context, d Deps, root, mode string) []Check {
	if d.ProbeTTS == nil {
		return nil
	}
	var checks []Check
	for _, provider := range []string{"edge", "local"} {
		if mode != "auto" && mode != provider {
			continue
		}
		langs := []string{"en-US", "uk-UA", "pl-PL", "es-ES"}
		for _, lang := range langs {
			detail, err := d.ProbeTTS(ctx, root, provider, lang)
			c := Check{Name: "tts:" + provider + ":" + lang, Required: mode != "auto" || provider == "local", Status: StatusOK, Detail: detail}
			if err != nil {
				c.Detail = err.Error()
				c.Status = StatusWARN
				if c.Required {
					c.Status = StatusFAIL
				}
			}
			checks = append(checks, c)
		}
	}
	return checks
}

// probeTTS exercises the actual adapter, without processing a queue or using brand text.
func probeTTS(ctx context.Context, root, provider, lang string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "adapters", "mutator", "tts")
	m, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return "", err
	}
	temp := filepath.Join(root, "temp")
	if err = os.MkdirAll(temp, 0755); err != nil {
		return "", err
	}
	wd, err := os.MkdirTemp(temp, "tts-check-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(wd)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	r := runner.New(orchestrator.NewPools(1, 1, 1), nil, nil, nil).WithToolchain(toolchain.Resolve(root))
	first, rest, _ := strings.Cut(samples[lang], " ")
	out, err := r.Execute(ctx, runner.Call{Manifest: m, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: "tts_check", Stage: models.StageMutator, SchemaVersion: "1.1", Workdir: wd,
		Payload: map[string]any{"text": samples[lang], "scenes": []string{first, rest}, "language": lang, "provider": provider},
	}})
	if err != nil {
		return "", fmt.Errorf("%w: %.350s %.200s", err, out.ErrorReason, out.Stderr)
	}
	data := out.Result.Data
	audio, _ := data["audio_path"].(string)
	words, _ := data["words_path"].(string)
	duration, _ := data["duration_ms"].(float64)
	st, err := os.Stat(audio)
	if err != nil || st.Size() <= 44 || duration <= 0 {
		return "", fmt.Errorf("missing TTS audio")
	}
	raw, err := os.ReadFile(words)
	var items []struct {
		Start int    `json:"start_ms"`
		End   int    `json:"end_ms"`
		Word  string `json:"word"`
	}
	if err != nil || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		return "", fmt.Errorf("missing TTS words")
	}
	counts, _ := data["scene_word_counts"].([]any)
	if len(counts) != 2 {
		return "", fmt.Errorf("missing TTS scene boundaries")
	}
	last := 0
	for _, w := range items {
		if w.Word == "" || w.Start < last || w.End <= w.Start || float64(w.End) > duration {
			return "", fmt.Errorf("invalid TTS timestamp %+v", w)
		}
		last = w.End
	}
	return fmt.Sprintf("%s %s: %d bytes, %.0f ms, %d words", data["engine"], data["voice"], st.Size(), duration, len(items)), nil
}
