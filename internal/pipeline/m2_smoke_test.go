package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/audioassets"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/toolchain"
	"farms/internal/validator"
)

// TestM2OfflineRender uses real adapters through the same managed runner as the
// factory. Only synthetic footage and a temporary project are used. No database.
func TestM2OfflineRender(t *testing.T) {
	if os.Getenv("FARMS_MEDIA_SMOKE") != "1" {
		t.Skip("set FARMS_MEDIA_SMOKE=1 to run the offline media chain")
	}
	t.Setenv("UV_OFFLINE", "1")
	encoder := "libx264"
	if os.Getenv("FFMPEG_ENCODER") == "h264_amf" {
		encoder = "h264_amf"
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	modelsDir := os.Getenv("FARMS_KOKORO_DIR")
	if modelsDir == "" {
		modelsDir = filepath.Join(root, "tools", "models", "kokoro")
	} else if !filepath.IsAbs(modelsDir) {
		t.Fatal("FARMS_KOKORO_DIR must be absolute")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	layout := toolchain.Resolve(root)
	project := t.TempDir()
	work := filepath.Join(project, "temp", "render")
	r := runner.New(nil, nil, nil, nil).WithToolchain(layout)
	run := func(workdir string, stage models.Stage, folder string, payload map[string]any) map[string]any {
		t.Helper()
		dir := filepath.Join(root, "adapters", folder)
		manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := r.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir,
			Request: models.AdapterRequest{JobID: "m2_smoke", Stage: stage, SchemaVersion: "1.1",
				Workdir: workdir, Payload: payload}})
		if err != nil || out.Result == nil || !out.Result.OK {
			t.Fatalf("%s: %v %.400s %.400s", stage, err, out.ErrorReason, out.Stderr)
		}
		return out.Result.Data
	}
	narration := []string{"Watch the bright square move across the screen.", "Now follow the other side."}
	voice := run(work, models.StageMutator, "mutator/tts", map[string]any{
		"provider": "local", "language": "en-US", "scenes": narration, "kokoro_models_dir": modelsDir,
	})
	if voice["engine"] != "kokoro" {
		t.Fatalf("expected Kokoro, got %v, fallbacks %v", voice["engine"], voice["fallbacks"])
	}
	raw, err := os.ReadFile(strVal(voice, "words_path"))
	if err != nil {
		t.Fatal(err)
	}
	var words []ttsWord
	if err := json.Unmarshal(raw, &words); err != nil {
		t.Fatal(err)
	}
	total := int64(floatVal(voice, "duration_ms"))
	counts, err := sceneWordCounts(voice, narration, len(words))
	if err != nil || len(counts) != 2 || counts[0] != 8 || counts[1] != 5 || total < 3500 {
		t.Fatalf("unexpected TTS response: %v, %v, %d ms", err, counts, total)
	}
	var last int64
	for _, w := range words {
		if w.Word == "" || w.StartMs < last || w.StartMs >= w.EndMs || w.EndMs > total {
			t.Fatalf("invalid timestamp %+v", w)
		}
		last = w.EndMs
	}
	command := func(ctx context.Context, name string, args ...string) (string, error) {
		bin, _, err := layout.LookPath(name)
		if err != nil {
			return "", err
		}
		out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
		return string(out), err
	}
	fixture := func(path, filter string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		log, err := command(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", filter,
			"-an", "-c:v", "libx264", "-pix_fmt", "yuv420p", path)
		if err != nil {
			t.Fatalf("%v: %s", err, log)
		}
	}
	fixture(filepath.Join(project, "data", "assets", "memes", "box.mp4"),
		"color=c=0x00ff00:s=320x240:d=1:r=30,drawbox=x=80:y=60:w=160:h=120:color=0xff4b37:t=fill,"+
			"drawbox=x=85:y=65:w=150:h=110:color=white:t=4")
	meme, ok := audioassets.ChooseMeme(project, "var_test")
	if !ok {
		t.Fatal("no overlay selected")
	}
	var segments []segment
	spans := sceneSpans(counts, words, total)
	for i, span := range spans {
		path := filepath.Join(work, fmt.Sprintf("clip%d.mp4", i))
		x := []int{460, 110}[i]
		background := []string{"0x12375a", "0x352459"}[i]
		fill := []string{"0x38dcc9", "0xffbb33"}[i]
		fixture(path, fmt.Sprintf("color=c=%s:s=640x360:d=6:r=30,drawgrid=w=40:h=40:t=1:c=white@0.04[bg];"+
			"color=c=%s:s=70x70:d=6:r=30,drawbox=x=0:y=0:w=iw:h=ih:c=white:t=5[box];"+
			"[bg][box]overlay=x='%d+25*sin(2*PI*t/3)':y='145+4*cos(2*PI*t/1.5)'", background, fill, x))
		segments = append(segments, segment{ShotPath: path, Scene: i + 1,
			DurationMs: span.EndMs - span.StartMs, SourceMs: 6000})
	}
	_, scenes := montage(segments, storyVoice{seconds: float64(total) / 1000}, "smoke", "uk-UA")
	result := run(work, models.StageRenderer, "renderer/ffmpeg_stable_ts", map[string]any{
		"mode": "multi_scene", "project_root": project, "ffmpeg_encoder": encoder, "fallback_to_x264": false,
		"scenes": scenes, "audio_path": voice["audio_path"], "words_path": voice["words_path"],
		"memes_path": meme.Path, "memes_sha256": meme.SHA256,
	})
	if result["encoder_used"] != encoder {
		t.Fatalf("requested %s, got %v", encoder, result["encoder_used"])
	}
	video := strVal(result, "video_path")
	m, err := validator.Probe(ctx, command, video)
	if err != nil || m.Problem != "" || !m.HasAudio || m.MeanDB == nil || *m.MeanDB < -50 ||
		m.Width != 1080 || m.Height != 1920 || math.Abs(m.VideoSec-m.AudioSec) > 0.1 ||
		math.Abs(m.VideoSec-float64(total)/1000) > 0.1 {
		t.Fatalf("invalid output %+v: %v", m, err)
	}
	ass, err := os.ReadFile(strVal(result, "subs_path"))
	if err != nil || !strings.Contains(string(ass), "Watch") || !strings.Contains(string(ass), "Now") {
		t.Fatalf("missing captions: %v", err)
	}
	// The renderer blends three frames at every third cut (tmix): their borders are mixed with the
	// background by design, so the crop check skips exactly those frames.
	blend, cum := map[int]bool{}, 0
	for j := 0; j+1 < len(scenes); j++ {
		cum += int(scenes[j]["duration_ms"].(int64))
		if j%3 == 0 {
			for f := cum * 30 / 1000; f <= cum*30/1000+3; f++ {
				blend[f] = true
			}
		}
	}
	checkM2Frames(t, ctx, command, video, m.VideoSec, min(2.0, float64(total)/4000), blend)
	t.Logf("%v/%v, %d words, %d ms, %s %dx%d, audio %.3fs video %.3fs mean %.1f dB",
		voice["engine"], voice["voice"], len(words), total, result["encoder_used"], m.Width, m.Height, m.AudioSec, m.VideoSec, *m.MeanDB)
	// go test -artifacts retains just the preview, subtitles and timings.
	preview, err := os.ReadFile(video)
	if err != nil {
		t.Fatal(err)
	}
	for name, payload := range map[string][]byte{"preview.mp4": preview, "subs.ass": ass, "words.json": raw} {
		if err := llm.WriteAtomic(filepath.Join(t.ArtifactDir(), name), payload); err != nil {
			t.Fatal(err)
		}
	}

	// Trigger an actual ONNX loader error, then verify the second CPU engine
	// works in the child process without any network request.
	broken := filepath.Join(project, "tools", "models", "kokoro")
	if err := os.MkdirAll(broken, 0755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kokoro-v1.0.onnx", "voices-v1.0.bin"} {
		if err := os.WriteFile(filepath.Join(broken, name), []byte("invalid model"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	fallback := run(filepath.Join(project, "temp", "fallback"), models.StageMutator, "mutator/tts", map[string]any{
		"provider": "local", "language": "en-US", "scenes": narration, "local_voice": "af_heart",
		"kokoro_models_dir": broken, "local_models_dir": filepath.Join(root, "tools", "models", "piper"),
	})
	if fallback["engine"] != "piper" || fallback["kokoro_fallback"] != true ||
		floatVal(fallback, "duration_ms") <= 0 || int(floatVal(fallback, "word_count")) != len(words) {
		t.Fatalf("invalid fallback %v", fallback)
	}
	t.Logf("invalid Kokoro model → %s/%s, %v words", fallback["engine"], fallback["voice"], fallback["word_count"])
}

// Decode thin strips of the rendered file to check every frame without
// keeping hundreds of MB of uncompressed 1080x1920 video in memory.
func checkM2Frames(t *testing.T, ctx context.Context, run validator.RunFunc, video string, seconds, overlayStart float64, blend map[int]bool) {
	t.Helper()
	frames := int(math.Round(seconds * 30))
	scan := func(filter string, width, height int, inspect func(frame int, rgb string)) {
		t.Helper()
		raw, err := run(ctx, "ffmpeg", "-v", "error", "-i", video, "-an", "-vf", filter,
			"-pix_fmt", "rgb24", "-f", "rawvideo", "-")
		stride := width * height * 3
		if err != nil || len(raw) != frames*stride {
			t.Fatalf("%s: got %d bytes for %d frames: %v", filter, len(raw), frames, err)
		}
		for i := 0; i < frames; i++ {
			inspect(i, raw[i*stride:(i+1)*stride])
		}
	}
	// Both moving targets are outside a centered crop. A single visible
	// white border indicates that part of the subject has been cut off.
	scan("crop=1080:2:0:950", 1080, 2, func(frame int, pixels string) {
		if blend[frame] {
			return
		}
		left, right := 1080, -1
		for i := 0; i < 1080*3; i += 3 {
			if min(pixels[i], pixels[i+1], pixels[i+2]) > 200 {
				left, right = min(left, i/3), max(right, i/3)
			}
		}
		if right-left < 330 || left < 8 || right >= 1072 {
			t.Fatalf("cropped subject in frame %d (white borders %d..%d)", frame, left, right)
		}
	})
	first, last, visible := frames, -1, 0
	scan("crop=320:2:590:640", 320, 2, func(frame int, pixels string) {
		if pixels[16*3+1] > pixels[16*3+2] {
			t.Fatalf("green background visible in frame %d", frame)
		}
		if pixels[160*3] > 170 && pixels[160*3+2] < 100 {
			first, last = min(first, frame), frame
			visible++
		}
	})
	if visible < 28 || visible > 32 || last-first+1 != visible || math.Abs(float64(first)/30-overlayStart) > 0.1 {
		t.Fatalf("unexpected overlay interval %d..%d (%d frames)", first, last, visible)
	}
	captions := 0
	scan("crop=780:180:120:1250,scale=195:45:flags=area", 195, 45, func(_ int, pixels string) {
		for i := 0; i < len(pixels); i += 3 {
			if min(pixels[i], pixels[i+1]) > 180 {
				captions++
				break
			}
		}
	})
	if captions*3 < frames*2 {
		t.Fatalf("captions visible on only %d/%d frames", captions, frames)
	}
	t.Logf("checked %d frames, overlay %d..%d, captions visible on %d frames", frames, first, last, captions)
}
