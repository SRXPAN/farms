package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/doctor"
)

func TestCanvasAndVoiceChooseSeparateDraftAndRecording(t *testing.T) {
	s, store, root := newTestServer(t)
	h, ctx, now := s.Handler(), context.Background(), time.Now()
	brand := createBrand(t, h, "films", "en-US", "US")
	topic, err := store.CreateTopic(ctx, brand, "Night", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := store.CreateTopicVideo(ctx, topic, "", `{"hook_text":"Last film","scenes":[{"narration":"Earlier"}]}`, now)
	if err != nil {
		t.Fatal(err)
	}
	m := `{"tts_engine":"piper","vad_cuts":[[150,75],[500,80]],"tts_seconds":1.2}`
	if _, err := store.Writer().Exec("UPDATE variants SET status='READY',render_manifest=? WHERE id=?", m, v.ID); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "temp", db.TopicSourceID(topic.ID), v.ID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "narration.wav")
	writeStudioTone(t, path)
	// Force the recording onto a different cursor page. Held drafts still supply the script.
	var latest string
	for i := 1; i <= 33; i++ {
		draft, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Hold: true, Preset: "short_40s",
			Script: fmt.Sprintf(`{"scenes":[{"narration":"Line %d"}]}`, i)}, now.Add(time.Duration(i)*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		latest = draft.ID
	}
	for i := 0; i < 6; i++ {
		file := filepath.Join(dir, fmt.Sprintf("shot-%d.jpg", i))
		if i != 5 {
			if err := os.WriteFile(file, []byte{1}, 0600); err != nil {
				t.Fatal(err)
			}
		}
		inserted, err := store.InsertTopicShots(ctx, topic.ID, []db.TopicShot{{FilePath: file + ".mp4", ThumbPath: file, DurationMs: 2500}}, now.Add(time.Duration(i)*time.Second))
		if err != nil || len(inserted) != 1 {
			t.Fatalf("insert shot: %v", err)
		}
		if err := store.MarkTopicShot(ctx, inserted[0].ID, i != 0); err != nil {
			t.Fatal(err)
		}
	}
	var canvas struct {
		Previews   map[string][]string
		Thumbnails map[string][]string
		Active     *canvasVideo            `json:"active_video"`
		ByBrand    map[string]*canvasVideo `json:"active_by_brand"`
	}
	rec := do(t, h, "GET", "/api/topics", nil, nil)
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &canvas) != nil {
		t.Fatalf("topics: %d %s", rec.Code, rec.Body)
	}
	previews, urls := canvas.Previews[topic.ID], canvas.Thumbnails[topic.ID]
	if len(previews) != 4 || len(urls) != 3 || urls[0] != "/media/shot/"+previews[0]+"/thumb" {
		t.Fatalf("previews: %v %v", previews, urls)
	}
	for _, url := range urls {
		if got := do(t, h, "GET", url, nil, nil); got.Code != 200 {
			t.Errorf("%s: %d", url, got.Code)
		}
	}
	head := canvas.Active
	if head == nil || head.ID != v.ID || head.Title != "Last film" || head.TopicID != topic.ID || head.Thumbnail != urls[0] || head.HasVideo ||
		canvas.ByBrand[brand] == nil || canvas.ByBrand[brand].ID != v.ID {
		t.Fatalf("wrong HUD: %+v", head)
	}
	script, voice, err := s.latestVoice(ctx, brand)
	if err != nil || script == nil || script.VariantID != latest || strings.Join(script.Lines, " ") != "Line 33" {
		t.Fatalf("script: %+v %v", script, err)
	}
	if voice == nil || voice.Kind != "narration" || voice.VariantID != v.ID || voice.DurationMs != 1000 || len(voice.Peaks) != peakBuckets ||
		!voice.VADKnown || voice.TrimmedMs != 155 || len(voice.VADCuts) != 2 {
		t.Fatalf("recording: %+v", voice)
	}
	if r := do(t, h, "GET", voice.Audio, nil, nil); r.Code != 200 {
		t.Fatalf("audio: %d", r.Code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	_, meta, err := s.latestVoice(ctx, brand)
	if err != nil || meta == nil || meta.Kind != "metadata" || meta.Audio != "" || meta.DurationMs != 1200 || len(meta.Peaks) != 0 {
		t.Fatalf("metadata fallback: %+v %v", meta, err)
	}
	if _, err := store.Writer().Exec("UPDATE variants SET storyboard_hold=0, status='RENDERING' WHERE id=?", latest); err != nil {
		t.Fatal(err)
	}
	active, _, err := s.canvasVideos(ctx, nil)
	if err != nil || active == nil || active.ID != latest || active.Stage != "voice" {
		t.Fatalf("busy HUD: %+v %v", active, err)
	}
	// A video from a donor has its text too, but its author speaks: the studio is told before it asks for a plan.
	for recipe, author := range map[string]bool{db.TopicRecipeID: false, "long_talking_basic": true} {
		if _, err := store.Writer().Exec("UPDATE variants SET recipe_id=? WHERE id=?", recipe, latest); err != nil {
			t.Fatal(err)
		}
		if script, _, err := s.latestVoice(ctx, brand); err != nil || script == nil || script.VariantID != latest || script.Author != author {
			t.Fatalf("%s: %+v %v", recipe, script, err)
		}
	}
}

func TestCanvasInFlightPublicationBeatsNewerReadyItem(t *testing.T) {
	s, store, _ := newTestServer(t)
	ctx, now := context.Background(), time.Now()
	brand := createBrand(t, s.Handler(), "films", "en-US", "US")
	topic, err := store.CreateTopic(ctx, brand, "Night", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.CreateTopicVideo(ctx, topic, "", `{"hook_text":"First"}`, now)
	if err != nil {
		t.Fatal(err)
	}
	next, err := store.CreateTopicVideo(ctx, topic, "", `{"hook_text":"Next"}`, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec("UPDATE variants SET status='READY' WHERE brand_id=?", brand); err != nil {
		t.Fatal(err)
	}
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: brand, Platform: "youtube", Handle: "@films"}, now)
	if err != nil {
		t.Fatal(err)
	}
	pub, _, err := store.CreateOrGetPublication(ctx, db.Publication{VariantID: first.ID, AccountID: acc.ID,
		Platform: acc.Platform, ScheduledAt: db.FormatTime(now)}, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ status, id string }{
		{"SCHEDULED", next.ID}, {"PUBLISHING", first.ID}, {"PUBLISHED", next.ID},
	} {
		if _, err := store.Writer().Exec("UPDATE publications SET status=? WHERE id=?", tc.status, pub.ID); err != nil {
			t.Fatal(err)
		}
		active, byBrand, err := s.canvasVideos(ctx, nil)
		if err != nil || active == nil || active.ID != tc.id || byBrand[brand] != active {
			t.Fatalf("%s: wrong active video %+v, %v", tc.status, active, err)
		}
		if tc.status == "PUBLISHING" && (active.Stage != "publish" || active.AccountID != acc.ID) {
			t.Fatalf("missing destination: %+v", active)
		}
	}
	for status, want := range map[string]string{"ACTION_REQUIRED": "Потрібна дія", "DRAFT_UPLOADED": "У чернетках"} {
		stage, label, _ := canvasStage(db.CanvasHead{Status: "READY", Publication: status})
		if stage != "publish" || label != want {
			t.Errorf("%s: unexpected %s/%s", status, stage, label)
		}
	}
}

func TestDiagnosticsMatrixAndSingleRecheck(t *testing.T) {
	rows := voiceMatrix([]doctor.Check{
		{Name: "tts:edge:en-US", Status: doctor.StatusOK},
		{Name: "tts:local:uk-UA", Status: doctor.StatusFAIL},
		{Name: "tts:kokoro", Status: doctor.StatusSKIP},
	})
	if len(rows) != 7 || rows[0].Edge == nil || rows[0].Kokoro == nil || rows[0].Piper != nil ||
		rows[6].Piper == nil || rows[6].Piper.Status != doctor.StatusFAIL || rows[6].Kokoro != nil || rows[6].RegionCode != "UA" ||
		rows[1].Language != "en-GB" || rows[2].Language != "de-DE" || rows[3].Language != "fr-FR" ||
		rows[4].Language != "es-ES" || rows[5].Language != "pl-PL" {
		t.Fatalf("missing probes must stay unknown: %+v", rows)
	}
	s, _, _ := newTestServer(t)
	s.prober.Client.Transport = fakeNet(func(r *http.Request) *http.Response {
		status := http.StatusUnauthorized
		if r.Header.Get("Authorization") == "test-value-never-echo-this" {
			status = http.StatusOK
		}
		return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}"))}
	})
	for _, tc := range []struct {
		key, val string
		status   doctor.Status
	}{
		{"stocks:pexels", "", doctor.StatusSKIP}, {"stocks:pexels", "test-value-never-echo-this", doctor.StatusOK},
		{"stocks:pexels", "revoked-never-echo-this", doctor.StatusFAIL},
	} {
		t.Setenv("PEXELS_API_KEY", tc.val)
		rec := do(t, s.Handler(), "GET", "/api/doctor?check="+tc.key, nil, nil)
		var data struct{ Check doctor.Check }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &data) != nil || data.Check.Name != tc.key || data.Check.Status != tc.status ||
			strings.Contains(rec.Body.String(), "never-echo") || strings.Contains(rec.Body.String(), "tts:") {
			t.Fatalf("single recheck failed: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := do(t, s.Handler(), "GET", "/api/doctor?check=ENV_SECRET", nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("unexpected check: %d", rec.Code)
	}
}
