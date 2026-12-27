package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/orchestrator"
	"farms/internal/recipes"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

func writeResult(data map[string]any) {
	b, _ := json.Marshal(models.AdapterResult{Type: "result", OK: true, Data: data})
	_, _ = os.Stdout.Write(append(b, '\n'))
	os.Exit(0)
}

// helperTopicScout mocks adapters/ingestion/footage_scout: 16 silent 3 s shots with three contact sheets.
func helperTopicScout(req models.AdapterRequest) {
	dir, _ := req.Payload["shots_dir"].(string)
	start := int(req.Payload["start_n"].(float64))
	root, _ := req.Payload["project_root"].(string)
	if f, err := os.OpenFile(filepath.Join(root, "scout.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		raw, _ := json.Marshal(req.Payload)
		_, _ = f.Write(append(raw, '\n'))
		_ = f.Close()
	}
	if os.Getenv("PIPE_SCOUT_DOWN") != "" {
		b, _ := json.Marshal(models.AdapterResult{Type: "result", ErrorCode: "TRANSIENT_ERROR", ErrorReason: "бібліотеки не відповіли"})
		_, _ = os.Stdout.Write(append(b, '\n'))
		os.Exit(1)
	}
	name, page, title, author, terms := "trailer", "https://youtu.be/gta6", "GTA 6 Trailer 2", "Rockstar Games", "CC BY"
	if targets, _ := req.Payload["targets"].([]any); len(targets) > 0 { // an archive with checked terms
		name = fmt.Sprintf("wiki_%d", start)
		page, title, author, terms = "https://commons.wikimedia.org/wiki/File:"+name+".webm", "Old bridge", "Olena K.", "CC BY 4.0 · https://creativecommons.org/licenses/by/4.0"
	}
	if os.Getenv("PIPE_SCOUT_EMPTY") != "" {
		b, _ := json.Marshal(models.AdapterResult{Type: "result", ErrorCode: "INVALID_MEDIA", ErrorReason: "не вдалося нарізати жодного плану",
			Data: map[string]any{"videos": []any{map[string]any{"url": "https://youtu.be/teaser"}}}})
		_, _ = os.Stdout.Write(append(b, '\n'))
		os.Exit(1)
	}
	_ = os.MkdirAll(filepath.Join(dir, "thumbs"), 0o755)
	var shots []map[string]any
	for i := 0; i < 16; i++ {
		mp4 := filepath.Join(dir, fmt.Sprintf("%s_%03d.mp4", name, i))
		thumb := filepath.Join(dir, "thumbs", fmt.Sprintf("%s_%03d.jpg", name, i))
		_ = os.WriteFile(mp4, []byte("silent-shot "+mp4), 0o644)
		_ = os.WriteFile(thumb, []byte("jpg"), 0o644)
		shots = append(shots, map[string]any{"n": start + i, "file_path": mp4, "thumb_path": thumb, "duration_ms": 3000,
			"source_url": page, "source_title": title, "author": author, "license_terms": terms, "taken_at": "2019-05-01"})
	}
	sheet := filepath.Join(filepath.Dir(dir), "sheets", "sheet_0001.jpg")
	_ = os.MkdirAll(filepath.Dir(sheet), 0o755)
	_ = os.WriteFile(sheet, []byte("\xff\xd8sheet"), 0o644)
	writeResult(map[string]any{"videos": []any{map[string]any{"id": name, "url": page}}, "shots": shots,
		"sheets": []any{map[string]any{"paths": []string{sheet, sheet, sheet}, "first_n": start, "count": 16}}})
}

// helperTTS mocks adapters/mutator/tts: 300 ms per written word at the normal rate. Line by line it keeps the
// recordings by their keys, like the real one.
func helperTTS(req models.AdapterRequest) {
	raw, _ := json.Marshal(req.Payload["lines"])
	var plan []struct {
		Scene  int         `json:"scene"`
		Who    string      `json:"who"`
		Tokens [][2]string `json:"tokens"`
		Rate   int         `json:"rate_pct"`
		Key    string      `json:"key"`
	}
	if err := json.Unmarshal(raw, &plan); err != nil || len(plan) == 0 {
		panic("the plan of the voice is missing")
	}
	if req.Payload["provider"] != "auto" && req.Payload["provider"] != "local" {
		panic("unexpected TTS provider")
	}
	whole, byLine := 0, req.Payload["voice_mode"] == "lines"
	if _, err := fmt.Sscanf(req.Payload["rate"].(string), "%d%%", &whole); err != nil {
		panic(err)
	}
	folder := filepath.Join(req.Workdir, "voice")
	_ = os.MkdirAll(folder, 0o755)
	counts, fresh, at := make([]int, plan[len(plan)-1].Scene), 0, 0
	var words, lines []map[string]any
	for _, l := range plan {
		ms, reused := 30000/(100+whole), false
		if byLine {
			ms = 30000 / (100 + l.Rate)
			file := filepath.Join(folder, l.Key+".wav")
			_, err := os.Stat(file)
			if reused = err == nil; !reused {
				fresh++
				_ = os.WriteFile(file, []byte("wav"), 0o644)
			}
		}
		counts[l.Scene-1] += len(l.Tokens)
		begin := at
		for _, tok := range l.Tokens {
			words = append(words, map[string]any{"start_ms": at, "end_ms": at + ms - 50, "word": tok[0], "shown": tok[0], "say": tok[1]})
			at += ms
		}
		lines = append(lines, map[string]any{"scene": l.Scene, "who": l.Who, "start_ms": begin, "end_ms": at - 50, "rate_pct": l.Rate, "reused": reused})
	}
	audio, wordsPath := filepath.Join(req.Workdir, "narration.mp3"), filepath.Join(req.Workdir, "words.json")
	_ = os.WriteFile(audio, []byte("mp3"), 0o644)
	if f, err := os.OpenFile(filepath.Join(req.Workdir, "tts.calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = f.WriteString(".")
		_ = f.Close()
	}
	raw, _ = json.Marshal(words)
	_ = os.WriteFile(wordsPath, raw, 0o644)
	writeResult(map[string]any{"engine": "piper", "voice": "en_demo", "audio_path": audio, "words_path": wordsPath, "duration_ms": at + 200,
		"scene_word_counts": counts, "mode": req.Payload["voice_mode"], "lines": lines, "missing": []string{}, "synthesized": fresh})
}

const storyScene16 = "the new city is alive and you can feel it in every street of the map"

func storyboardJSON(angle string) string {
	scenes := make([]map[string]any, 6)
	for i := range scenes {
		scenes[i] = map[string]any{"narration": storyScene16, "shot": i + 1, "mood": "epic"}
	}
	b, _ := json.Marshal(map[string]any{"angle_title": angle, "hook_summary": "why " + angle,
		"hook_text":    "This is why the new city will change everything",
		"caption_text": "Here is what you need to know about the new map. Follow for more!",
		"hashtags":     []string{"#gta6"}, "scenes": scenes})
	return string(b)
}

var rangeRe = regexp.MustCompile(`run from (\d+) to (\d+)`)

func topicLLMServer(t *testing.T, prompts *[]string, sawImage *atomic.Bool) *httptest.Server {
	var calls atomic.Int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var text string
		content := req.Messages[0].Content
		if len(content) > 0 && content[0] == '[' { // multimodal parts
			var parts []map[string]any
			_ = json.Unmarshal(content, &parts)
			text, _ = parts[0]["text"].(string)
			sawImage.Store(len(parts) == 4 && strings.HasPrefix(parts[1]["image_url"].(map[string]any)["url"].(string), "data:image/jpeg;base64,"))
		} else {
			_ = json.Unmarshal(content, &text)
		}
		*prompts = append(*prompts, text)
		reply := ""
		if m := rangeRe.FindStringSubmatch(text); m != nil {
			var first, last int
			_, _ = fmt.Sscan(m[1], &first)
			_, _ = fmt.Sscan(m[2], &last)
			var shots []map[string]any
			for n := first; n <= last; n++ {
				shots = append(shots, map[string]any{"n": n, "tags": []string{"city", "night"}, "is_clean": true})
			}
			b, _ := json.Marshal(map[string]any{"shots": shots})
			reply = string(b)
		} else {
			reply = storyboardJSON(fmt.Sprintf("Angle %d", calls.Add(1)))
		}
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": reply}}}})
		_, _ = w.Write(b)
	}))
}

// Topic-First Autopilot end to end on mocked adapters: scout -> Vision tags -> 2 storyboards with
// angle memory -> TTS -> multi_scene montage -> validation -> auto-approve -> outbox export.
func TestTopicAutopilotEndToEnd(t *testing.T) {
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()
	seedBrand(t, store, "brand_en", "en-US")
	montage := db.DefaultStudioU3()
	montage.SubColor, montage.SubPosPct, montage.CameraMotion, montage.DuckDB, montage.RenderEncoder = "#FF3366", 32, "pan", -18, "libx264"
	if err := store.SetStudioU3(ctx, "brand_en", montage, regressNow); err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, "brand_en", "GTA 6", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	var prompts []string
	var sawImage atomic.Bool
	srv := topicLLMServer(t, &prompts, &sawImage)
	defer srv.Close()
	cfg := config.Config{TTSProvider: "auto", LLMProvider: "openai", LLMBaseURL: srv.URL + "/v1", LLMAPIKey: "k", LLMModel: "m",
		IngestMaxHeight: 1080, FFMPEGEncoder: "auto", JitterMinMinutes: -15, JitterMaxMinutes: 25}
	gate, _ := sanity.LoadDir(filepath.Join(root, "config"))
	cat, err := recipes.LoadDir(filepath.Join(root, "config", "recipes"))
	if err != nil {
		t.Fatalf("recipes incl. topic_autopilot.json must load: %v", err)
	}
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))
	eng := &Engine{Root: root, Config: cfg, Store: store, Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		LLM: llm.NewClient(cfg, cache, nil).WithLedger(store), Cache: cache, Sanity: gate, Recipes: cat, Layout: toolchain.Resolve(root),
		Hardware: toolchain.HardwareProfile{EffectiveDevice: "cpu", VideoEncoder: "libx264"}, Now: func() time.Time { return regressNow },
		RunCmd: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "ffprobe" {
				return `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"29.0"},{"codec_type":"audio","duration":"29.0"}],"format":{"duration":"29.0"}}`, nil
			}
			return "[Parsed_volumedetect_0] max_volume: -14.0 dB\nI: -17.2 LUFS\n", nil
		}}

	sc, err := eng.scoutTopic(ctx, topic.ID)
	if err != nil || sc.ShotsAdded != 16 || sc.Clean != 16 || !sawImage.Load() {
		t.Fatalf("scout+Vision: %+v err=%v image=%v", sc, err, sawImage.Load())
	}
	gen, err := eng.generateTopicVideos(ctx, topic.ID, 2)
	if err != nil || len(gen.Created) != 2 {
		t.Fatalf("generate: %+v err=%v", gen, err)
	}
	for _, id := range gen.Created { // each script knows its own call, Vision stays shared
		if u, err := store.VideoUsage(ctx, id); err != nil || u.Calls != 1 {
			t.Fatalf("LLM usage of %s: %+v %v", id, u, err)
		}
	}
	if all, err := store.ListTopicShots(ctx, topic.ID); err != nil || all[0].Author != "Rockstar Games" || all[0].License != "CC BY" {
		t.Fatalf("shot credit is lost: %+v %v", all[0], err)
	}
	if !strings.Contains(prompts[len(prompts)-1], "Angle 1") {
		t.Error("the second storyboard prompt must list the already used angle (topic memory)")
	}
	permit(t, store) // nothing with unknown rights approves itself
	t.Run("single storyboard rerender", func(t *testing.T) {
		testRenderEdit(t, eng, gen.Created)
	})
	draft, err := eng.orderStories(ctx, topic.ID, 1, StoryOrder{Hold: true})
	if err != nil || len(draft.Created) != 1 {
		t.Fatal(draft, err)
	}
	sum, err := eng.RunOnce(ctx, "boot-topic", false)
	if err != nil || sum.VariantsRendered != 1 || sum.PublicationsExported != 2 {
		t.Fatalf("render+export: %+v err=%v", sum, err)
	}
	for _, w := range sum.Warnings {
		if strings.Contains(w, "re-fanout") {
			t.Errorf("topic sources must never be re-fanned out: %s", w)
		}
	}
	req := readRequest(t, filepath.Join(root, "temp", db.TopicSourceID(topic.ID), gen.Created[0], "request.json"))
	if req["mode"] != "multi_scene" {
		t.Fatalf("renderer must get multi_scene, got %v", req["mode"])
	}
	// The montage studio reaches the renderer (subtitles, camera, ducking, pinned encoder).
	style, _ := req["sub_style"].(map[string]any)
	if style["color"] != "#FF3366" || style["pos_pct"] != float64(32) || req["camera_motion"] != "pan" ||
		req["duck_db"] != float64(-18) || req["ffmpeg_encoder"] != "libx264" || req["voice_lufs"] != float64(-14) {
		t.Fatalf("montage studio settings missing from the render request: %v", req)
	}
	var total float64
	for _, s := range req["scenes"].([]any) {
		total += s.(map[string]any)["duration_ms"].(float64)
	}
	if total != 96*300+200 {
		t.Errorf("scene durations must cover exactly the narration (%d ms), got %.0f", 96*300+200, total)
	}
	shots, _ := store.ListTopicShots(ctx, topic.ID)
	used := 0
	for _, sh := range shots {
		used += sh.UsageCount
	}
	angles, _ := store.ListTopicAngles(ctx, topic.ID)
	if v, err := store.GetVariantView(ctx, draft.Created[0]); err != nil || !v.StoryboardHold || v.Status != "MUTATED" || v.VideoPath != nil {
		t.Fatalf("held storyboard consumed by Run: %v %v", v, err)
	}
	if used < 12 || len(angles) != 3 {
		t.Errorf("shot usage and angle memory must be recorded: used=%d angles=%d", used, len(angles))
	}
	t.Run("B8", func(t *testing.T) {
		old, err := eng.generateTopicVideos(ctx, topic.ID, 1)
		if err != nil || len(old.Created) != 1 {
			t.Fatalf("old variant: %+v %v", old, err)
		}
		foreign := seedReadyVariant(t, store, "https://youtu.be/dQw4w9WgXcQ", "brand_en", writeVideo(t, filepath.Join(root, "temp", "foreign.mp4")), regressNow)
		fresh, pass, err := eng.generateAndRender(ctx, "boot-b8", topic.ID, 1)
		if err != nil || len(fresh.Created) != 1 || pass.VariantsRendered != 1 || pass.PublicationsExported != 1 || pass.SourcesProcessed != 0 {
			t.Fatalf("targeted pass: %+v %+v %v", fresh, pass, err)
		}
		v, err := store.GetVariantView(ctx, old.Created[0])
		if err != nil || v.Status != "MUTATED" {
			t.Fatalf("old variant touched: %+v %v", v, err)
		}
		v, err = store.GetVariantView(ctx, foreign)
		if err != nil || v.PubStatus != "" {
			t.Fatalf("foreign publication: %+v %v", v, err)
		}
		id := old.Created[0]
		if _, err := store.Writer().Exec("UPDATE variants SET next_retry_at=? WHERE id=?", db.FormatTime(regressNow.Add(-time.Hour)), id); err != nil {
			t.Fatal(err)
		}
		if _, err := store.BackoffStatus(ctx, "variant", id, regressNow); err != nil {
			t.Fatalf("due variant hidden: %v", err)
		}
		retry, err := eng.retryJob(ctx, "boot-retry", "variant", id)
		if err != nil || retry.VariantsRendered != 1 || retry.SourcesProcessed != 0 || retry.PublicationsExported != 1 {
			t.Fatalf("variant retry: %+v %v", retry, err)
		}
		if _, err := eng.retryJob(ctx, "boot-retry", "variant", id); err == nil {
			t.Fatal("duplicate retry accepted")
		}
		// Invalid caption from the storyboard mock must still cause a new attempt.
		if _, err := store.Writer().Exec("UPDATE source_clips SET status='READY' WHERE id=(SELECT clip_id FROM variants WHERE id=?)", foreign); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Writer().Exec("UPDATE variants SET status='PENDING',next_retry_at=? WHERE id=?", db.FormatTime(regressNow.Add(time.Hour)), foreign); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.retryJob(ctx, "boot-caption", "variant", foreign); err != nil {
			t.Fatal(err)
		}
		v, err = store.GetVariantView(ctx, foreign)
		if err != nil || (v.Status == "PENDING" && v.RetryCount == 0) {
			t.Fatalf("caption skipped: %+v %v", v, err)
		}
		src, _, err := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", regressNow)
		if err != nil || src.Status != "PENDING" || src.RetryCount != 0 {
			t.Fatalf("donor touched: %+v %v", src, err)
		}
	})
}

func TestSceneSpansFollowWordBoundaries(t *testing.T) {
	words := make([]ttsWord, 9)
	for i := range words {
		words[i] = ttsWord{StartMs: int64(i) * 500, EndMs: int64(i)*500 + 400}
	}
	got := sceneSpans([]int{3, 2, 4}, words, 5000)
	want := []span{{0, 1500}, {1500, 2500}, {2500, 5000}}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("spans=%v want %v", got, want)
		}
	}
	even := sceneSpans([]int{1, 1}, nil, 4000) // no timestamps: even split, still monotonic
	if even[0].EndMs != 2000 || even[1].EndMs != 4000 {
		t.Errorf("fallback spans %v", even)
	}
	if len(spokenWords("Wow — 2026 , is it real ?")) != 5 { // Wow, 2026, is, it, real
		t.Error("punctuation-only tokens are not spoken words")
	}
}

func TestValidateStoryboardRules(t *testing.T) {
	e := &Engine{}
	ok := topicStoryboard{AngleTitle: "Map size", Scenes: make([]storyScene, 6)}
	for i := range ok.Scenes {
		ok.Scenes[i] = storyScene{Narration: storyScene16, Shot: i + 1}
	}
	short := monetize.PresetFor(monetize.Short40)
	if _, err := e.validateStoryboard(ok, 8, "en-US", short, nil); err != nil {
		t.Fatalf("valid storyboard rejected: %v", err)
	}
	dup := ok
	dup.Scenes = append([]storyScene(nil), ok.Scenes...)
	dup.Scenes[1].Shot = 1
	if _, err := e.validateStoryboard(dup, 8, "en-US", short, nil); err == nil {
		t.Error("a repeated shot must be rejected")
	}
	if _, err := e.validateStoryboard(ok, 5, "en-US", short, nil); err == nil {
		t.Error("shot numbers beyond the offered pool must be rejected")
	}
	if _, err := e.validateStoryboard(ok, 8, "en-US", monetize.PresetFor(monetize.Rewards70), nil); err == nil {
		t.Error("a 40 s script must not pass for a 70 s video")
	}
	if _, err := e.validateStoryboard(ok, 8, "en-US", short, []db.TopicAngle{{AngleTitle: "map size"}}); err == nil {
		t.Error("an already used angle must be rejected")
	}
}
