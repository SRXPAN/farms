package pipeline

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/models"
	"farms/internal/qc"
	"farms/internal/runner"
	"farms/internal/speech"
	"farms/internal/staging"
	"farms/internal/toolchain"
)

// studioOf returns the Node Studio settings of a brand. Without a store or on a read error the
// pipeline keeps the defaults it always had, so a broken settings row never stops production;
// the error is logged so the owner can see why the studio values were not applied.
func (e *Engine) studioOf(ctx context.Context, brandID string) db.StudioBrand {
	if e.Store == nil {
		return db.DefaultStudioBrand()
	}
	st, err := e.Store.GetStudioBrand(ctx, brandID)
	if err != nil {
		e.warn(nil, "налаштування студії не прочитано, використано типові", "brand_id", brandID, "err", err)
		return db.DefaultStudioBrand()
	}
	return st
}

// ttsPayload is the part of the TTS request that the brand chooses: engine, base tempo and pauses.
func (e *Engine) ttsPayload(st db.StudioBrand, vadTrim bool) map[string]any {
	provider := e.Config.TTSProvider
	extra := map[string]any{}
	switch st.TTSEngine {
	case "edge":
		provider = "edge"
	case "kokoro":
		provider = "local"
	case "piper":
		provider, extra["local_engine"] = "local", "piper"
	}
	extra["provider"] = provider
	extra["vad_trim"] = vadTrim
	extra["vad_max_pause_ms"] = st.VADPauseMs
	extra["vad_keep_pause_ms"] = st.VADKeepPauseMs
	extra["voice_lufs"] = st.VoiceLUFS
	if st.VoiceID != "" && st.TTSEngine != "edge" {
		extra["local_voice"] = st.VoiceID
	}
	extra["local_models_dir"] = filepath.Join(e.Root, "tools", "models", "piper")
	extra["kokoro_models_dir"] = filepath.Join(e.Root, "tools", "models", "kokoro")
	extra["silero_models_dir"] = filepath.Join(e.Root, "tools", "models", "silero")
	return extra
}

// EngineState tells the studio whether a voice engine can speak the brand's language here.
type EngineState struct {
	available map[string]bool
	OK        bool   `json:"ok"`
	Note      string `json:"note,omitempty"`
}

// VoiceEngines checks the local model files the TTS adapter would look for.
func VoiceEngines(root, language string) map[string]EngineState {
	lang := speechKey(language)
	out := map[string]EngineState{"edge": {OK: true, Note: "мережа"}}
	kokoro := filepath.Join(root, "tools", "models", "kokoro")
	switch {
	case lang != "en" && lang != "en-gb" && lang != "fr":
		out["kokoro"] = EngineState{Note: "немає голосів"}
	case !isFile(filepath.Join(kokoro, "kokoro-v1.0.onnx")) || !isFile(filepath.Join(kokoro, "voices-v1.0.bin")):
		out["kokoro"] = EngineState{Note: "немає моделі"}
	case lang == "en":
		out["kokoro"] = EngineState{OK: true, Note: "CPU"}
	default:
		ids := kokoroIDs(filepath.Join(kokoro, "voices-v1.0.bin"), lang)
		out["kokoro"] = EngineState{Note: "немає голосів"}
		if len(ids) > 0 {
			out["kokoro"] = EngineState{OK: true, Note: "CPU", available: ids}
		}
	}
	out["piper"] = EngineState{Note: "немає моделі"}
	m := filepath.Join(root, "tools", "models", "piper", piperNames[lang]+".onnx")
	if piperNames[lang] != "" && isFile(m) && isFile(m+".json") {
		out["piper"] = EngineState{OK: true, Note: "CPU"}
	}
	return out
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

var samples = map[string]string{
	"fr": "Voici la voix de cette chaîne. Une courte pause. Puis l’histoire continue.",
	"en": "Here is how this channel sounds. Short pause. Then the story goes on.",
	"uk": "Ось так звучить цей канал. Коротка пауза. А далі історія триває.",
	"pl": "Tak brzmi ten kanał. Krótka pauza. A potem historia trwa dalej.",
	"es": "Así suena este canal. Una pausa corta. Y la historia continúa.",
	"de": "So klingt dieser Kanal. Eine kurze Pause. Dann geht die Geschichte weiter.",
}

// SampleText is the phrase of a voice preview: two pauses, so the VAD threshold is audible.
func SampleText(language string) string {
	lang := strings.ToLower(strings.SplitN(strings.ReplaceAll(language, "_", "-"), "-", 2)[0])
	if text, ok := samples[lang]; ok {
		return text
	}
	return samples["en"]
}

// SamplePath is the narration of one preview. Unknown IDs resolve to a path that does not exist.
func SamplePath(root, id string) string {
	if !models.IsValidSafeID(id) || !strings.HasPrefix(id, "tts_") {
		return ""
	}
	for _, name := range []string{"narration.wav", "narration.mp3"} {
		if p := filepath.Join(root, "temp", "studio", id, name); isFile(p) {
			return p
		}
	}
	return ""
}

// Sample is one spoken preview.
type Sample struct {
	ID, AudioPath, Engine, Voice string
	TrimmedMs                    int64
	Cuts                         [][2]int64
	Fallbacks                    []string
	Tokens                       []speech.Token // what is read against what is written
	Missing                      []string       // written words the voice did not confirm
}

// SampleOrder is a phrase with the unsaved settings of the studio.
type SampleOrder struct {
	Brand   db.Brand
	Studio  db.StudioBrand
	Speech  db.SpeechStyle
	VADTrim bool
	Text    string // empty speaks SampleText
	Guest   bool   // the second voice of a dialogue
	RatePct int    // tempo of the role of a scene
}

// SpeakSample runs the TTS adapter on one phrase. The result lives in temp/studio, which Disk Guard expires
// like any other temp folder; no variant is touched.
func SpeakSample(ctx context.Context, root string, cfg config.Config, store *db.Store, logger *slog.Logger, o SampleOrder) (Sample, error) {
	var out Sample
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	e, _, err := BuildEngine(ctx, root, cfg, store, logger)
	if err != nil {
		return out, err
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	out.ID = "tts_" + hex.EncodeToString(buf)
	dir := filepath.Join(e.Root, "adapters", "mutator", "tts")
	manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
	if err != nil {
		return out, err
	}
	text := strings.TrimSpace(o.Text)
	if text == "" {
		text = SampleText(o.Brand.Language)
	}
	plan := e.planVoice(o.Brand, phrase(text, o.Guest), o.Studio, o.Speech, o.VADTrim)
	plan.Mode, plan.Lines[0].role = voiceLines, o.RatePct
	out.Tokens = plan.Lines[0].Tokens
	var brandID *string // a sample for a brand that is not made yet has no owner
	if o.Brand.ID != "" {
		brandID = &o.Brand.ID
	}
	res, err := e.Runner.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir, Request: models.AdapterRequest{
		JobID: out.ID, Stage: models.StageMutator, SchemaVersion: "1.1", Workdir: filepath.Join(e.Root, "temp", "studio", out.ID),
		BrandID: brandID, Payload: plan.payload(o.Studio.VoiceRatePct)}})
	if err != nil {
		reason := strings.TrimSpace(res.ErrorReason)
		if reason == "" {
			reason = err.Error()
		}
		return out, errors.New("озвучка: " + reason)
	}
	data := res.Result.Data
	out.AudioPath, out.Engine, out.Voice = strVal(data, "audio_path"), strVal(data, "engine"), strVal(data, "voice")
	if o.Guest {
		out.Voice = strVal(data, "guest_voice")
	}
	out.TrimmedMs = int64(floatVal(data, "vad_trimmed_ms"))
	out.Cuts, out.Fallbacks, out.Missing = vadCuts(data), texts(data["fallbacks"]), texts(data["missing"])
	return out, nil
}

// phrase is a story of one line.
func phrase(text string, guest bool) topicStoryboard {
	sc := storyScene{Narration: text}
	if guest {
		sc.Show = &staging.Show{Type: staging.Dialogue, Turns: []staging.Turn{{Who: "b", Text: text}}}
	}
	return topicStoryboard{Scenes: []storyScene{sc}}
}

func texts(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// vadCuts reads [position_ms, removed_ms] pairs reported by the TTS adapter.
func vadCuts(data map[string]any) [][2]int64 {
	list, _ := data["vad_cuts"].([]any)
	out := make([][2]int64, 0, len(list))
	for _, item := range list {
		pair, ok := item.([]any)
		if !ok || len(pair) != 2 {
			continue
		}
		at, okA := pair[0].(float64)
		cut, okB := pair[1].(float64)
		if okA && okB && at >= 0 && cut > 0 {
			out = append(out, [2]int64{int64(at), int64(cut)})
		}
	}
	return out
}

// InspectAgain measures a finished video once more with the QC rules of its variant. Nothing is
// stored: the studio shows the result next to the verdict the pipeline recorded.
func InspectAgain(ctx context.Context, root string, cfg config.Config, store *db.Store, v db.Variant) (qc.Report, error) {
	e := &Engine{Root: root, Config: cfg, Store: store, Layout: toolchain.Resolve(root)}
	limits, _, err := e.qcLimits(ctx, v)
	if err != nil {
		return qc.Report{}, err
	}
	var manifest renderManifest
	if json.Unmarshal([]byte(v.RenderManifest), &manifest) == nil {
		limits.ExpectedSec, limits.HostSide = float64(manifest.ExpectedMs)/1000, manifest.MascotSide
	}
	video, subs := "", ""
	if v.VideoPath != nil {
		video = *v.VideoPath
		subs = filepath.Join(filepath.Dir(video), "subs.ass")
	}
	return qc.Inspect(ctx, e.runCmd, video, subs, limits, e.now())
}
