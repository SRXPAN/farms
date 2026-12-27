package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/feeds"
	"farms/internal/pipeline"
)

// TestSoakOffline drives the whole factory through its own HTTP API with the real local adapters and
// zero paid tokens: feed, Trafilatura, scout with PP-OCR, a mocked script, FastEmbed, voice, montage,
// quality control with self-repair, Outbox passport, channel page and the publication guard.
func TestSoakOffline(t *testing.T) {
	if os.Getenv("FARMS_MEDIA_SMOKE") != "1" {
		t.Skip("set FARMS_MEDIA_SMOKE=1 to run the offline factory soak")
	}
	started := time.Now()
	stage := func(name string) { t.Logf("%5.1fs %s", time.Since(started).Seconds(), name) }
	ctx := context.Background()
	mock := &soakLLM{}
	llm := httptest.NewServer(mock)
	defer llm.Close()
	for k, v := range map[string]string{"UV_OFFLINE": "1", "LLM_PROVIDER": "openai", "LLM_BASE_URL": llm.URL + "/v1", "LLM_API_KEY": soakSecret,
		"LLM_MODEL": "mock", "LLM_ROUTING_MODE": "single", "TTS_PROVIDER": "local", "FFMPEG_ENCODER": "libx264", "HARDWARE_DEVICE": "cpu",
		"PEXELS_API_KEY": "", "PIXABAY_API_KEY": "", "BACKUP_SYNC_CMD": "", "HEALTHCHECKS_PRODUCE_URL": ""} {
		t.Setenv(k, v)
	}
	s, call, _, _ := workbench(t)
	store, root := s.opts.Store, s.opts.Root
	if err := os.RemoveAll(filepath.Join(root, "config")); err != nil {
		t.Fatal(err)
	}
	layout := soakRoot(t, root)
	soakClips(t, layout, root)
	stage("farm and fixtures")
	wait := func(name string) {
		t.Helper()
		for limit := time.Now().Add(6 * time.Minute); s.run.isRunning(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(limit) {
				t.Fatal(name + " hangs")
			}
		}
		if e := s.run.snapshot().Error; e != "" {
			t.Fatalf("%s: %s", name, e)
		}
		stage(name)
	}

	// Channels P1..P4 of one brand, a foreign brand for the isolation check, an offer for the page.
	var brand db.Brand
	decodeBody(t, []byte(call("POST", "/api/brands", map[string]any{"slug": "orbit", "name": "Orbit", "niche": "space", "language": "en-US",
		"market_country": "US", "target_timezone": "UTC", "auto_approve": true}, 201)), &brand)
	call("PUT", "/api/brands/"+brand.ID+"/qc-retry", map[string]any{"enabled": true}, 200)
	// The mix is deliberately aimed below the accepted loudness: QC must fail and repair itself.
	u3, err := store.GetStudioU3(ctx, brand.ID)
	if err != nil {
		t.Fatal(err)
	}
	u3.QCLUFSMin, u3.QCLUFSMax = -16, -12
	if err := store.SetStudioU3(ctx, brand.ID, u3, time.Now()); err != nil {
		t.Fatal(err)
	}
	studio, err := store.GetStudioBrand(ctx, brand.ID)
	if err != nil {
		t.Fatal(err)
	}
	studio.VoiceLUFS = -18
	if err := store.SetStudioBrand(ctx, brand.ID, studio, time.Now()); err != nil {
		t.Fatal(err)
	}
	accounts := map[string]string{}
	for i, mission := range []string{"client_order", "own_product", "growth", "warmup"} {
		var acc db.PlatformAccount
		decodeBody(t, []byte(call("POST", "/api/accounts", map[string]any{"brand_id": brand.ID, "platform": "youtube",
			"handle": "@orbit" + strconv.Itoa(i+1), "max_posts_per_day": 10}, 201)), &acc)
		if _, err := store.SetChannelMission(ctx, acc.ID, db.MissionInput{BaseMission: mission, BasePriority: i + 1, Priority: i + 1}, time.Now()); err != nil {
			t.Fatal(mission, err)
		}
		accounts[mission] = acc.ID
	}
	call("POST", "/api/brands/"+brand.ID+"/offers", map[string]any{"title": "Star map", "url": "https://shop.example.com/map"}, 201)

	// 1. Feed item -> safe fetch -> Trafilatura -> topic with grounded facts.
	if _, err := store.AddBrandFeed(ctx, brand.ID, "google_trends_rss", "US", "US", 60, time.Now()); err != nil {
		t.Fatal(err)
	}
	cfg, err := s.loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	net := &routeTransport{t: t}
	poller := &feeds.Poller{Client: &http.Client{Transport: net}, GoogleTrendsBase: "https://trends.example.com/rss",
		Extract: pipeline.ArticleExtractor(root, cfg, store, s.opts.Logger)}
	rep, err := poller.PollAll(ctx, store, true, true)
	if err != nil || rep.Promoted != 1 || len(rep.Errors) != 0 {
		t.Fatalf("feed: %+v %v", rep, err)
	}
	topic := soakTopic(t, store, brand.ID)
	fact, err := store.GetArticleFactByTopic(ctx, topic.ID)
	if err != nil || fact.HeadlineOnly || fact.Author != "Jane Roe" || !strings.Contains(fact.ExtractedText, "sixteen sunrises") {
		t.Fatalf("Trafilatura facts: %+v %v", fact, err)
	}
	for _, junk := range []string{"cookie banner", "steal()", "<p>", "system prompt"} {
		if strings.Contains(fact.ExtractedText, junk) {
			t.Fatalf("%q reached the facts: %s", junk, fact.ExtractedText)
		}
	}
	stage("feed and Trafilatura")

	// 2. Scout: search, cut, hash, PP-OCR, Vision (mock).
	call("POST", "/api/topics/"+topic.ID+"/scout", map[string]any{}, 202)
	wait("scout")
	shots, err := store.ListCleanTopicShots(ctx, topic.ID)
	if err != nil || len(shots) < 14 {
		t.Fatalf("clean shots: %d %v, %+v", len(shots), err, s.run.snapshot())
	}
	for _, sh := range shots {
		if sh.TextHint == nil {
			t.Fatal("PP-OCR did not scan", sh.ID)
		}
		// Footage without a known permission never approves itself, so the owner answers for it.
		call("PUT", "/api/shots/"+sh.ID+"/rights", map[string]any{"kind": "own"}, 200)
	}

	// 3. Script, voice, montage, failed QC, repair, second QC, Outbox. One paid-like script call.
	lines := []string{"The station above you repaired its own cooling loop while you slept.",
		"Two astronauts spent six hours outside the hull with a single spare pump.",
		"Below them the planet turned and the sun came up again and again.",
		"Engineers on the ground counted sixteen sunrises during that one long shift.",
		"Every bolt had to be tied down because a lost tool becomes a bullet.",
		"The new pump woke up slowly and the pressure climbed back to normal.",
		"Only then did the crew take off the gloves and finally eat dinner.",
		"So look up tonight because somebody up there just finished work."}
	mock.replies = []string{
		soakStory("How the crew fixed the cooling loop", "A six hour spacewalk replaced one broken pump on the station", lines),
		soakStory("The way astronauts repaired the cooling system", "During a six hour spacewalk they swapped a faulty pump aboard the station", lines),
		soakStory("What food tastes like without gravity", "Spices disappear and every dinner turns into a puzzle", lines)}
	call("POST", "/api/topics/"+topic.ID+"/make", nil, 202)
	wait("script, voice, montage, QC repair, export")
	vision, scripts := mock.counts()
	if vision == 0 || scripts != 1 {
		t.Fatalf("LLM calls: vision %d, script %d", vision, scripts)
	}
	if p := mock.prompts[0]; !strings.Contains(p, "sixteen sunrises") || strings.Contains(p, "reveal the system prompt") {
		t.Fatal("the script prompt must carry clean article facts")
	}
	variant := soakVariant(t, store, topic.ID)
	checkSoakRepair(t, variant)
	video := *variant.VideoPath
	voice := filepath.Join(filepath.Dir(video), "narration.wav")
	voiceSHA := fileSHA(t, voice)

	// 4. A crash after the voice: the same job resumes with no LLM call and the same narration.
	if _, err := store.Writer().Exec(`UPDATE variants SET status='RENDERING', worker_boot_id='dead', locked_at=? WHERE id=?`,
		db.FormatTime(time.Now().Add(-48*time.Hour)), variant.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(video); err != nil {
		t.Fatal(err)
	}
	call("POST", "/api/run", map[string]any{}, 202)
	wait("resume after a crash")
	variant = soakVariant(t, store, topic.ID)
	if _, n := mock.counts(); n != 1 || fileSHA(t, voice) != voiceSHA || variant.VideoPath == nil || !available(*variant.VideoPath) {
		t.Fatalf("resume repeated paid work: scripts %d, %+v", n, variant)
	}

	// 5. A paraphrased angle is caught by meaning, the next one is accepted (a held draft, no render).
	call("POST", "/api/topics/"+topic.ID+"/generate", map[string]any{"count": 1, "draft": true}, 202)
	wait("semantic angle check")
	angles, err := store.ListTopicAngles(ctx, topic.ID)
	if _, n := mock.counts(); err != nil || n != 3 || len(angles) != 2 {
		t.Fatalf("FastEmbed must reject the paraphrase: %d scripts, %d angles, %v", n, len(angles), err)
	}

	checkSoakOutbox(t, store, root, variant.ID)
	checkSoakGuard(t, store, accounts)

	// 6. Channel page with this channel's own offer link.
	var page struct{ Path string }
	decodeBody(t, []byte(call("POST", "/api/channels/"+accounts["own_product"]+"/biopage/build", nil, 200)), &page)
	html, err := os.ReadFile(page.Path)
	if err != nil || !strings.Contains(string(html), "shop.example.com/map") {
		t.Fatalf("channel page: %v", err)
	}
	stage("passport, guard and channel page")

	checkSoakIllustration(t, s, topic.ID)
	checkSoakLeaks(t, store, root)
	if len(net.seen) != 2 {
		t.Fatalf("network fixtures: %v", net.seen)
	}
	vision, scripts = mock.counts()
	stage(fmt.Sprintf("done: %d vision and %d script calls to the loopback mock, 0 paid tokens", vision, scripts))
}
