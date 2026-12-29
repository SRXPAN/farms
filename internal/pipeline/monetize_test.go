package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/llm"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/orchestrator"
	"farms/internal/runner"
	"farms/internal/sanity"
	"farms/internal/toolchain"
)

const sellingLine = "Download the free guide"

// moneyFarm is a brand with one topic, 120 clean shots and mocked adapters.
type moneyFarm struct {
	*Engine
	topic    db.Topic
	prompts  []string
	measured string // duration reported by ffprobe
}

func newMoneyFarm(t *testing.T, reply func(prompt string, call int) string) *moneyFarm {
	t.Helper()
	t.Setenv("GO_WANT_PIPE_HELPER", "1")
	root := setupTestPipelineRoot(t)
	store := openRegressStore(t, root)
	ctx := context.Background()
	if _, err := store.CreateBrand(ctx, db.Brand{ID: "brand_en", Slug: "en", Name: "EN", Niche: "games", Language: "en-US", MarketCountry: "US",
		TargetTimezone: "Europe/Kyiv", CTAText: sellingLine, OfferURL: "https://example.com/go?aff={clickid}", AutoApprove: true}, regressNow); err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateAccount(ctx, db.PlatformAccount{ID: "acc_en", BrandID: "brand_en", Platform: "tiktok", Handle: "@en",
		ExecutionMode: "manual_outbox", CTAMode: "bio_link", MaxPostsPerDay: 10}, regressNow); err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateTopic(ctx, "brand_en", "GTA 6", nil, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	var rows []db.TopicShot
	for i := range 120 {
		rows = append(rows, db.TopicShot{SourceURL: "https://youtu.be/a", FilePath: filepath.Join(root, fmt.Sprintf("%d.mp4", i)), DurationMs: 4000})
	}
	shots, err := store.InsertTopicShots(ctx, topic.ID, rows, regressNow)
	if err != nil {
		t.Fatal(err)
	}
	var verdicts []db.ShotVerdict
	for _, sh := range shots {
		verdicts = append(verdicts, db.ShotVerdict{ShotID: sh.ID, Tags: []string{"city"}, IsClean: true})
	}
	if err := store.ApplyShotVerdicts(ctx, verdicts); err != nil {
		t.Fatal(err)
	}

	permit(t, store)

	f := &moneyFarm{topic: topic, measured: "38.0"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content json.RawMessage }
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var prompt string
		if json.Unmarshal(req.Messages[0].Content, &prompt) != nil { // text and pictures
			var parts []struct{ Text string }
			_ = json.Unmarshal(req.Messages[0].Content, &parts)
			prompt = parts[0].Text
		}
		f.prompts = append(f.prompts, prompt)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{
			"content": reply(prompt, len(f.prompts))}}}})
	}))
	t.Cleanup(srv.Close)
	cfg := config.Config{TTSProvider: "auto", LLMProvider: "openai", LLMBaseURL: srv.URL + "/v1", LLMAPIKey: "k", LLMModel: "m",
		IngestMaxHeight: 1080, FFMPEGEncoder: "auto", JitterMinMinutes: -15, JitterMaxMinutes: 25}
	gate, err := sanity.LoadDir(filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	cache := llm.NewCache(filepath.Join(root, "data", "cache"))
	f.Engine = &Engine{Root: root, Config: cfg, Store: store, Runner: runner.New(orchestrator.NewPools(1, 2, 2), nil, nil, nil),
		LLM: llm.NewClient(cfg, cache, nil), Cache: cache, Sanity: gate, Layout: toolchain.Resolve(root), Now: func() time.Time { return regressNow },
		RunCmd: func(_ context.Context, name string, _ ...string) (string, error) {
			if name == "ffprobe" {
				return `{"streams":[{"codec_type":"video","width":1080,"height":1920,"duration":"` + f.measured + `"},{"codec_type":"audio","duration":"` + f.measured + `"}],"format":{"duration":"` + f.measured + `"}}`, nil
			}
			return "mean_volume: -17.0 dB\nmax_volume: -1.0 dB\nI: -17.2 LUFS\n", nil
		}}
	return f
}

// storyReply is a script with the given number of 16-word scenes.
func storyReply(angle, caption string, scenes int) string {
	list := make([]map[string]any, scenes)
	for i := range list {
		list[i] = map[string]any{"narration": storyScene16, "shot": i + 1}
	}
	b, _ := json.Marshal(map[string]any{"angle_title": angle, "hook_summary": "why", "hook_text": "This is why the new city will change everything",
		"caption_text": caption, "hashtags": []string{"#gta6"}, "scenes": list})
	return string(b)
}

const plainCaption = "Here is what you need to know about the new map and the city."

func TestRewardsVideoIsLongerThanAMinute(t *testing.T) {
	f := newMoneyFarm(t, func(_ string, call int) string {
		if call == 1 { // a 40 s script is sent back first
			return storyReply("Short", plainCaption, 6)
		}
		return storyReply(fmt.Sprintf("Angle %d", call), plainCaption, 13)
	})
	ctx := context.Background()
	policy := monetize.Policy{Preset: monetize.Rewards70}
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, policy); err != nil {
		t.Fatal(err)
	}
	f.measured = "64.6"
	gen, sum, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil || len(gen.Created) != 1 || sum.PublicationsExported != 1 {
		t.Fatalf("%+v %+v %v", gen, sum, err)
	}
	if len(f.prompts) != 2 || !strings.Contains(f.prompts[0], "175-215 words") || !strings.Contains(f.prompts[0], "12-16 scenes") {
		t.Fatalf("prompts %d:\n%s", len(f.prompts), f.prompts[0])
	}
	req := readRequest(t, filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), gen.Created[0], "request.json"))
	var total float64
	for _, s := range req["scenes"].([]any) {
		total += s.(map[string]any)["duration_ms"].(float64)
	}
	// 208 words take 62.6 s in the mock, already inside the range at the normal tempo.
	if total < 62000 || total > 78000 {
		t.Fatalf("montage of %.0f ms", total)
	}
	v, err := f.Store.GetVariantView(ctx, gen.Created[0])
	if err != nil || v.DurationPreset != monetize.Rewards70 || v.QCStatus != db.QCPassed || v.Status != "READY" || v.PubStatus != "EXPORTED" || *v.DurationSec != 64.6 {
		t.Fatalf("%+v %v", v, err)
	}

	// Anything below 61 s earns nothing, so it must never be published automatically.
	f.measured = "60.9"
	gen, sum, err = f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil || sum.PublicationsExported != 0 {
		t.Fatal(sum, err)
	}
	if v, err = f.Store.GetVariantView(ctx, gen.Created[0]); err != nil || v.QCStatus != db.QCFailed || v.Status != "REVIEW_BUFFER" ||
		v.PubID != "" || !strings.Contains(v.QCReport, "60.90") {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestVoiceTempoKeepsThePreset(t *testing.T) {
	p := monetize.PresetFor(monetize.Rewards70)
	for sec, want := range map[float64]int{61: -5, 56: -13, 54: -15, 53: 0, 40: 0, 120: 3, 150: 0} {
		if got := fitRate(sec, p); got != want {
			t.Errorf("%.0f s: %d%%, expected %d%%", sec, got, want)
		}
	}
	// 12 scenes of 16 words last 57.8 s in the mock and need a slower second take.
	f := newMoneyFarm(t, func(_ string, call int) string { return storyReply(fmt.Sprint("Angle ", call), plainCaption, 12) })
	ctx := context.Background()
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Rewards70}); err != nil {
		t.Fatal(err)
	}
	f.measured = "64"
	gen, sum, err := f.generateAndRender(ctx, "boot", f.topic.ID, 1)
	if err != nil || sum.VariantsRendered != 1 {
		t.Fatal(sum, err)
	}
	var words []ttsWord
	raw, err := os.ReadFile(filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), gen.Created[0], "words.json"))
	if err != nil || json.Unmarshal(raw, &words) != nil || words[len(words)-1].EndMs < 62000 {
		t.Fatalf("second take is still short: %v %v", words[len(words)-1], err)
	}
}

func TestCTARotation(t *testing.T) {
	f := newMoneyFarm(t, func(prompt string, call int) string {
		caption := plainCaption
		if call == 2 { // the model ignores the organic rule once
			caption += " " + strings.ToUpper(sellingLine) + "!"
		}
		return storyReply(fmt.Sprint("Angle ", call), caption, 7)
	})
	ctx := context.Background()
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Short40}); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for range 2 {
		gen, _, err := f.generateAndRender(ctx, "boot", f.topic.ID, 5)
		if err != nil || len(gen.Created) != 5 || len(gen.Warnings) != 0 {
			t.Fatal(gen, err)
		}
		ids = append(ids, gen.Created...)
	}
	if len(f.prompts) != 11 {
		t.Fatalf("%d prompts, the selling organic script must be rewritten once", len(f.prompts))
	}
	for i, id := range ids {
		v, err := f.Store.GetVariantView(ctx, id)
		if err != nil || v.Status != "READY" {
			t.Fatal(v.Status, err)
		}
		pubs, err := f.Store.ListOutboxPublications(ctx, "EXPORTED")
		if err != nil || len(pubs) != 10 {
			t.Fatal(len(pubs), err)
		}
		var meta struct {
			CTAText  string `json:"cta_text"`
			OfferURL string `json:"offer_url"`
		}
		var caption string
		for _, p := range pubs {
			if p.VariantID == id {
				files, _ := filepath.Glob(filepath.Join(f.Root, "outbox", "*", "acc_en", p.ID, "meta.json"))
				if len(files) != 1 {
					t.Fatal(files)
				}
				raw, _ := os.ReadFile(files[0])
				if err := json.Unmarshal(raw, &meta); err != nil {
					t.Fatal(err)
				}
				caption = p.CaptionText
			}
		}
		if (i+1)%5 != 0 {
			if v.CTAApplied || v.OfferURL != "" || meta.CTAText != "" || meta.OfferURL != "" || strings.Contains(strings.ToLower(caption), strings.ToLower(sellingLine)) {
				t.Fatalf("video %d must be organic: %+v %+v %q", i+1, v, meta, caption)
			}
			continue
		}
		link, err := url.Parse(v.OfferURL)
		if err != nil || !v.CTAApplied || !strings.HasSuffix(caption, sellingLine) || meta.CTAText != sellingLine || meta.OfferURL != v.OfferURL {
			t.Fatalf("video %d must sell: %+v %+v %q %v", i+1, v, meta, caption, err)
		}
		q := link.Query()
		if q.Get("utm_source") != "tiktok" || q.Get("utm_campaign") != "gta-6" || q.Get("utm_content") != id || !strings.Contains(v.OfferURL, "aff={clickid}") {
			t.Fatal(v.OfferURL)
		}
	}
}

func TestPlanVideo(t *testing.T) {
	f := newMoneyFarm(t, nil)
	ctx := context.Background()
	brand, err := f.Store.GetBrandByID(ctx, "brand_en")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, mode, text, offer string
		applied, rotate, warned bool
	}{
		{"always", monetize.CTAAlways, sellingLine, brand.OfferURL, true, false, false},
		{"first slot", monetize.CTARatio, sellingLine, brand.OfferURL, false, true, false},
		{"off", monetize.CTAOff, sellingLine, brand.OfferURL, false, false, false},
		{"nothing to sell", monetize.CTAAlways, "", "", false, false, false},
		{"link only", monetize.CTAAlways, "", brand.OfferURL, true, false, false},
		{"broken link", monetize.CTAAlways, sellingLine, "javascript:alert(1)", true, false, true},
	} {
		if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{CTA: tc.mode}); err != nil {
			t.Fatal(err)
		}
		b := brand
		b.CTAText, b.OfferURL = tc.text, tc.offer
		p, err := f.planVideo(ctx, b, f.topic.ID, "gta-6")
		if err != nil || p.cta.Applied != tc.applied || p.cta.Rotate != tc.rotate || (p.warning != "") != tc.warned || tc.warned && p.cta.Offer != "" {
			t.Errorf("%s: %+v %v", tc.name, p, err)
		}
		if tc.applied == (p.check("visit https://example.com") != nil) {
			t.Errorf("%s: links are allowed only in paid videos", tc.name)
		}
	}
}

func TestRecoverStartup(t *testing.T) {
	f := newMoneyFarm(t, func(_ string, call int) string { return storyReply(fmt.Sprint("Angle ", call), plainCaption, 7) })
	ctx := context.Background()
	if err := f.Store.SetTopicPolicy(ctx, f.topic.ID, monetize.Policy{Preset: monetize.Short40}); err != nil {
		t.Fatal(err)
	}
	gen, err := f.generateTopicVideos(ctx, f.topic.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	id := gen.Created[0]
	sent := seedReadyVariant(t, f.Store, "https://youtu.be/dQw4w9WgXcQ", "brand_en", writeVideo(t, filepath.Join(f.Root, "temp", "sent.mp4")), regressNow)
	if _, _, err := f.Store.CreateOrGetPublication(ctx, db.Publication{ID: "pub_sent", VariantID: sent, AccountID: "acc_en", Platform: "tiktok",
		ScheduledAt: db.FormatTime(regressNow)}, regressNow); err != nil {
		t.Fatal(err)
	}
	if ok, err := f.Store.ClaimJob(ctx, db.TableVariants, id, "MUTATED", "RENDERING", "dead", time.Now()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := f.Store.Writer().Exec("UPDATE platform_accounts SET publish_mode='camoufox'"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.Writer().Exec("UPDATE publications SET status='PUBLISHING',worker_boot_id='dead'"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetTopicStatus(ctx, f.topic.ID, db.TopicScouting, "", regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetAutoTopic(ctx, f.topic.ID, true, 1, 6); err != nil {
		t.Fatal(err)
	}
	part := filepath.Join(f.Root, "temp", "cut.mp4.part")
	if err := os.WriteFile(part, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := PassOptions{Root: f.Root, Store: f.Store, LockPath: filepath.Join(f.Root, "data", "factory.lock")}

	lock, err := db.AcquireDaemonLock(o.LockPath)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := RecoverStartup(ctx, o); err != nil || r != (db.StartupReport{}) {
		t.Fatal("a running process must not be disturbed", r, err)
	}
	lock.Release()
	r, err := RecoverStartup(ctx, o)
	if err != nil || r.Jobs != 1 || r.Topics != 1 || r.Parts != 1 || r.Check != 1 {
		t.Fatalf("%+v %v", r, err)
	}
	pub, err := f.Store.GetVariantView(ctx, sent)
	if err != nil || pub.PubStatus != string(models.PubActionRequired) {
		t.Fatal("an interrupted submission must wait for the operator", pub.PubStatus, err)
	}
	topic, err := f.Store.GetTopic(ctx, f.topic.ID)
	if err != nil || topic.Status != db.TopicReady {
		t.Fatal(topic.Status, err)
	}
	todo, err := f.Store.UnfinishedAutoVariants(ctx, time.Now())
	if err != nil || len(todo) != 1 || !todo[id] {
		t.Fatal("the autopilot must finish the interrupted video", todo, err)
	}
	if again, err := RecoverStartup(ctx, o); err != nil || again != (db.StartupReport{}) {
		t.Fatal(again, err)
	}
}
