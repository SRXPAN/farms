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

	"farms/internal/artpack"
	"farms/internal/artpack/testkit"
	"farms/internal/db"
	"farms/internal/mascots"
	"farms/internal/models"
	"farms/internal/runner"
	"farms/internal/staging"
	"farms/internal/toolchain"
	"farms/internal/validator"
)

// TestM2OfflineRenderStage draws a video of footage, a scheme and the host with the real voice and renderer:
// the finished file is measured, a repeat draws nothing again, and a lost character is reported.
func TestM2OfflineRenderStage(t *testing.T) {
	if os.Getenv("FARMS_MEDIA_SMOKE") != "1" {
		t.Skip("set FARMS_MEDIA_SMOKE=1 to run the offline media chain")
	}
	t.Setenv("UV_OFFLINE", "1")
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	layout, project := toolchain.Resolve(root), t.TempDir()
	work := filepath.Join(project, "temp", "render")
	for _, dir := range []string{"config/mascots", "data/assets/fonts"} {
		if err := os.CopyFS(filepath.Join(project, dir), os.DirFS(filepath.Join(root, dir))); err != nil {
			t.Fatal(err)
		}
	}
	r := runner.New(nil, nil, nil, nil).WithToolchain(layout)
	run := func(stage models.Stage, folder string, payload map[string]any) runner.Outcome {
		t.Helper()
		dir := filepath.Join(root, "adapters", folder)
		manifest, err := runner.LoadManifest(filepath.Join(dir, "adapter.json"))
		if err != nil {
			t.Fatal(err)
		}
		out, _ := r.Execute(ctx, runner.Call{Manifest: manifest, AdapterDir: dir,
			Request: models.AdapterRequest{JobID: "stage_smoke", Stage: stage, SchemaVersion: "1.1", Workdir: work, Payload: payload}})
		return out
	}
	command := func(ctx context.Context, name string, args ...string) (string, error) {
		bin, _, err := layout.LookPath(name)
		if err != nil {
			return "", err
		}
		out, err := exec.CommandContext(ctx, bin, args...).CombinedOutput()
		return string(out), err
	}

	lines := []string{"The bus number seven leaves the river today.", "It runs from 09:00 to 12:00 over the new bridge.", "So come early and enjoy the ride."}
	spoken := run(models.StageMutator, "mutator/tts", map[string]any{"provider": "local", "language": "en-US", "scenes": lines,
		"kokoro_models_dir": filepath.Join(root, "tools", "models", "kokoro")})
	if spoken.Result == nil || !spoken.Result.OK {
		t.Fatalf("voice: %s %.400s", spoken.ErrorReason, spoken.Stderr)
	}
	voice := spoken.Result.Data
	var words []ttsWord
	raw, err := os.ReadFile(strVal(voice, "words_path"))
	if err != nil || json.Unmarshal(raw, &words) != nil {
		t.Fatal(err)
	}
	total := int64(floatVal(voice, "duration_ms"))
	counts, err := sceneWordCounts(voice, lines, len(words))
	if err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(work, "clip.mp4")
	if log, err := command(ctx, "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=640x360:d=8:r=30", "-c:v", "libx264", "-pix_fmt", "yuv420p", clip); err != nil {
		t.Fatal(log)
	}

	sb := topicStoryboard{Scenes: []storyScene{
		{Narration: lines[0], Show: &staging.Show{Type: staging.Corner, Emotion: staging.Curious}},
		{Narration: lines[1], Show: &staging.Show{Type: staging.Scheme, Emotion: staging.Neutral, Must: true, Graphic: &staging.Graphic{Kind: staging.Number, Value: "09:00–12:00", Text: "Bus 7", Label: "scheme"}}},
		{Narration: lines[2], Show: &staging.Show{Type: staging.Host, Emotion: staging.Delight}},
	}}
	spans := sceneSpans(counts, words, total)
	var segments []segment
	for i, sp := range spans {
		seg := segment{Scene: i + 1, DurationMs: sp.EndMs - sp.StartMs, Show: sb.Scenes[i].Show}
		if i == 0 {
			seg.ShotID, seg.ShotPath, seg.SourceMs = "shot_a", clip, 8000
		}
		segments = append(segments, seg)
	}
	e := &Engine{Root: project}
	render := func(host string) (map[string]any, []stageAnswer) {
		t.Helper()
		who, ok := mascots.Resolve(project, host, 0, 0)
		if host == "library" {
			pack, files := testkit.Bolt(t, project)
			if err := pack.Save(project, files); err != nil {
				t.Fatal(err)
			}
			who, ok = libraryChoice(project, artpack.Edition{Pack: pack, Key: pack.Key()}, 0), true
		}
		if !ok {
			t.Fatal("no character ", host)
		}
		edit, scenes := montage(segments, storyVoice{seconds: float64(total) / 1000}, "smoke", "en-US")
		p := map[string]any{"mode": "multi_scene", "project_root": project, "ffmpeg_encoder": "libx264", "scenes": scenes,
			"audio_path": voice["audio_path"], "words_path": voice["words_path"], "sub_style": map[string]any{}}
		hostExtras(p, db.HostStyle{SizePct: 38, Side: "left"}, who, true, sb, spans)
		e.stageExtras(p, who, true, sb)
		out := run(models.StageRenderer, "renderer/ffmpeg_stable_ts", p)
		if out.Result == nil || !out.Result.OK {
			t.Fatalf("render: %s %.600s", out.ErrorReason, out.Stderr)
		}
		var answers []stageAnswer
		raw, _ := json.Marshal(out.Result.Data["stage"])
		if err := json.Unmarshal(raw, &answers); err != nil || len(answers) != 3 {
			t.Fatalf("%s %v", raw, err)
		}
		edit.Mascot = who.ID
		out.Result.Data["lost"] = edit.staged(sb, out.Result.Data)
		return out.Result.Data, answers
	}

	first, answers := render("neko")
	m, err := validator.ProbeWithFreeze(ctx, command, strVal(first, "video_path"), 2, "")
	if err != nil || m.Problem != "" || m.Frozen || m.Width != 1080 || m.Height != 1920 || math.Abs(m.VideoSec-float64(total)/1000) > .15 || math.Abs(m.VideoSec-m.AudioSec) > .15 {
		t.Fatalf("%+v %v", m, err)
	}
	for _, a := range answers {
		if !a.Host || a.Problem != "" || a.Reused {
			t.Fatalf("%+v", answers)
		}
	}
	if first["lost"] != "" {
		t.Fatal(first["lost"])
	}

	// After a restart only the changed scene is drawn.
	sb.Scenes[2].Show = &staging.Show{Type: staging.Host, Emotion: staging.Serious, Pose: "shrug"}
	segments[2].Show = sb.Scenes[2].Show
	if _, answers = render("neko"); !answers[0].Reused || !answers[1].Reused || answers[2].Reused {
		t.Fatalf("%+v", answers)
	}
	sb.Scenes[1].Show.Pose = "point"
	sb.Scenes[2].Show.Prop = "lens"
	sb.Scenes[2].Show.Pose = "hold"
	art, drawn := render("library")
	if art["lost"] != "" || !strings.Contains(fmt.Sprint(drawn[1].Layers), "point.png") || !strings.Contains(fmt.Sprint(drawn[2].Layers), "glass.png") || !strings.Contains(fmt.Sprint(drawn[0].Layers), "tie.png") {
		t.Fatalf("%+v %v", drawn, art["mascot_problem"])
	}
	if path := os.Getenv("E7_CONTACT"); path != "" {
		if log, err := command(ctx, "ffmpeg", "-v", "error", "-i", strVal(art, "video_path"), "-vf", fmt.Sprintf("fps=%.4f,scale=180:-2,tile=5x3", 14980/float64(total)), "-frames:v", "1", "-y", path); err != nil {
			t.Fatal(log)
		}
	}
	sb.Scenes[2].Show.Prop = ""
	// A pack that has lost its body cannot act: a required host is named, scene by scene.
	if err := os.Remove(filepath.Join(project, "config", "mascots", "neko", "head.png")); err != nil {
		t.Fatal(err)
	}
	if _, ok := mascots.Resolve(project, "neko", 0, 0); ok {
		t.Fatal("a broken pack is still offered")
	}
	if err := os.WriteFile(filepath.Join(project, "config", "mascots", "bolt", "head.png"), []byte("not a picture"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken, answers := render("bolt")
	if lost := fmt.Sprint(broken["lost"]); answers[2].Host || !strings.Contains(lost, "сцена 2") || !strings.Contains(lost, "сцена 3") || strings.Contains(lost, "сцена 1") {
		t.Fatalf("%v %+v", broken["lost"], answers)
	}
}
