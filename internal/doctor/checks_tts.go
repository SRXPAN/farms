package doctor

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/models"
	"farms/internal/orchestrator"
	"farms/internal/regions"
	"farms/internal/runner"
	"farms/internal/toolchain"
)

var samples = map[string]struct {
	text          string
	piper         string
	optionalPiper bool
}{
	"en-US": {"The morning sun lights up the quiet city.", "en_US-lessac-medium", false},
	"en-GB": {"The neighbours walk through the garden.", "en_GB-cori-medium", true},
	"de-DE": {"Heute scheint die Sonne über der Stadt.", "de_DE-thorsten-medium", true},
	"fr-FR": {"Écoutez les oiseaux près de la rivière.", "fr_FR-siwis-medium", true},
	"uk-UA": {"Ранкове сонце освітлює тихе місто.", "uk_UA-ukrainian_tts-medium", false},
	"pl-PL": {"Dzień dobry, jak się masz?", "pl_PL-darkman-medium", false},
	"es-ES": {"Buenos días, ¿cómo estás?", "es_ES-sharvard-medium", false},
}

func piperReady(root, lang string, c *Check) bool {
	sample := samples[lang]
	missing := 0
	for _, ext := range []string{".onnx", ".onnx.json"} {
		info, err := os.Stat(filepath.Join(root, "tools", "models", "piper", sample.piper+ext))
		if os.IsNotExist(err) {
			missing++
		} else if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			c.Status, c.Detail = StatusFAIL, "перевірте файл "+sample.piper+ext
			if sample.optionalPiper {
				c.Status, c.Required = StatusWARN, false
			}
			return false
		}
	}
	if missing == 0 {
		return true
	}
	c.Status, c.Detail = StatusFAIL, "немає файлів .onnx та .onnx.json для Piper "+sample.piper
	if sample.optionalPiper {
		c.Status, c.Required = StatusSKIP, false
		if missing == 1 {
			c.Status, c.Detail = StatusWARN, "неповна модель Piper "+sample.piper
		}
	}
	return false
}

func hasPiper(root, lang string) bool {
	found, _ := filepath.Glob(filepath.Join(root, "tools", "models", "piper", samples[lang].piper+".onnx*"))
	return len(found) > 0
}

func ttsTasks(ctx context.Context, d Deps, root, mode string) []func() []Check {
	if d.ProbeTTS == nil {
		return nil
	}
	var tasks []func() []Check
	for _, provider := range []string{"edge", "local"} {
		if mode != "auto" && mode != provider {
			continue
		}
		for _, region := range regions.All() {
			lang := region.Locale
			if _, ok := samples[lang]; !ok {
				continue
			}
			provider, lang := provider, lang
			tasks = append(tasks, func() []Check {
				c := Check{Name: "tts:" + provider + ":" + lang, Required: mode != "auto" || provider == "local", Status: StatusOK}
				if provider == "local" && !piperReady(root, lang, &c) {
					if d.Installed && c.Status == StatusFAIL && !hasPiper(root, lang) {
						c.Status, c.Required, c.Detail = StatusSKIP, false, "Голос не встановлено"
					}
					return []Check{c}
				}
				detail, err := d.ProbeTTS(ctx, root, provider, lang)
				c.Detail = detail
				if err != nil {
					c.Detail = err.Error()
					c.Status = StatusWARN
					if c.Required {
						c.Status = StatusFAIL
					}
					if timedOut(ctx, err) || strings.Contains(err.Error(), string(models.CoreErrTimeout)) {
						c.Status, c.Detail = StatusWARN, slowHint
					}
				}
				return []Check{c}
			})
		}
	}
	return tasks
}

func checkTTS(ctx context.Context, d Deps, root, mode string) []Check {
	return runGroups(maxDoctorWorkers, ttsTasks(ctx, d, root, mode))
}

// Check the optional model independently: a successful Piper fallback is not
// evidence that Kokoro works, and vice versa.
func checkKokoro(ctx context.Context, d Deps, root, mode string) Check {
	return checkKokoroLocale(ctx, d, root, mode, "en-US")
}

func kokoroVoice(lang, id string) bool {
	switch lang {
	case "en-US":
		return id == "af_heart"
	case "en-GB":
		return len(id) > 3 && (strings.HasPrefix(id, "bf_") || strings.HasPrefix(id, "bm_"))
	case "fr-FR":
		return id == "ff_siwis"
	}
	return false
}

func hasKokoroVoice(root, lang string) (bool, error) {
	z, err := zip.OpenReader(filepath.Join(root, "tools", "models", "kokoro", "voices-v1.0.bin"))
	if err != nil {
		return false, err
	}
	defer z.Close()
	for _, file := range z.File {
		id, ok := strings.CutSuffix(file.Name, ".npy")
		if ok && file.UncompressedSize64 > 0 && kokoroVoice(lang, id) {
			return true, nil
		}
	}
	return false, nil
}

func checkKokoroLocale(ctx context.Context, d Deps, root, mode, lang string) Check {
	c := Check{Name: "tts:kokoro", Status: StatusSKIP, Detail: "опційні ваги не встановлено у tools/models/kokoro"}
	if lang != "en-US" {
		c.Name += ":" + lang
	}
	if mode == "edge" {
		c.Detail = "TTS_PROVIDER=edge, локальні голоси вимкнено"
		return c
	}
	missing := 0
	for _, file := range []string{"kokoro-v1.0.onnx", "voices-v1.0.bin"} {
		info, err := os.Stat(filepath.Join(root, "tools", "models", "kokoro", file))
		if os.IsNotExist(err) {
			missing++
		} else if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			c.Status, c.Detail = StatusWARN, "перевірте файл "+file
			return c
		}
	}
	if missing == 2 {
		return c
	}
	if missing != 0 {
		c.Status, c.Detail = StatusWARN, "потрібні обидва файли kokoro-v1.0.onnx та voices-v1.0.bin"
		return c
	}
	if lang != "en-US" {
		available, err := hasKokoroVoice(root, lang)
		if err != nil {
			c.Status, c.Detail = StatusWARN, "перевірте архів voices-v1.0.bin"
			return c
		}
		if !available {
			c.Detail = "у voices-v1.0.bin немає голосу для " + lang
			return c
		}
	}
	if d.ProbeTTS == nil {
		c.Detail = "синтез Kokoro не перевірено"
		return c
	}
	detail, err := d.ProbeTTS(ctx, root, "kokoro", lang)
	if err != nil {
		c.Status, c.Detail = StatusWARN, "не вдалося підтвердити синтез Kokoro на CPU"
		return c
	}
	c.Status, c.Detail = StatusOK, detail
	return c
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
	ctx, cancel := context.WithTimeout(ctx, ttsWait)
	defer cancel()
	r := runner.New(orchestrator.NewPools(1, 1, 1), nil, nil, nil).WithToolchain(toolchain.Resolve(root))
	first, rest, _ := strings.Cut(samples[lang].text, " ")
	payload := map[string]any{
		"text": samples[lang].text, "scenes": []string{first, rest}, "language": lang, "provider": provider,
		"local_models_dir":  filepath.Join(root, "tools", "models", "piper"),
		"kokoro_models_dir": filepath.Join(root, "tools", "models", "kokoro"),
	}
	if provider == "kokoro" {
		payload["provider"] = "local"
		if lang == "en-US" {
			payload["local_voice"] = "af_heart"
		}
	} else if provider == "local" {
		payload["local_engine"], payload["local_voice"] = "piper", samples[lang].piper
	}
	out, err := r.Execute(ctx, runner.Call{Manifest: m, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: "tts_check", Stage: models.StageMutator, SchemaVersion: "1.1", Workdir: wd,
		Payload: payload,
	}})
	if err != nil {
		return "", fmt.Errorf("%w: %.350s %.200s", err, out.ErrorReason, out.Stderr)
	}
	data := out.Result.Data
	voice, _ := data["voice"].(string)
	if (provider == "kokoro" && (data["engine"] != "kokoro" || !kokoroVoice(lang, voice))) ||
		(provider == "local" && (data["engine"] != "piper" || voice != samples[lang].piper)) ||
		(provider == "edge" && (data["engine"] != "edge-tts" || !strings.HasPrefix(voice, lang+"-"))) {
		return "", fmt.Errorf("не вдалося підтвердити вибраний рушій та голос для %s", lang)
	}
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
