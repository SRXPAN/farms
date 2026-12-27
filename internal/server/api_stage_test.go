package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/pipeline"
	"farms/internal/staging"
)

// The editor of the show over the real routes: only listed values, a fresh revision, one brand.
func TestStageOverHTTP(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx, store, now := context.Background(), s.opts.Store, time.Now()
	v, err := store.CreateStoryboard(ctx, topic, db.Storyboard{Script: strings.ReplaceAll(bareScript, "%TOPIC%", topic.ID), Preset: monetize.Short40, Hold: true, AngleTitle: "Quiet escape",
		Text: &db.ScriptText{OrderKey: "k", Review: `{"critic":"m"}`}}, now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	var view pipeline.StageView
	open := func(body string) {
		t.Helper()
		view = pipeline.StageView{}
		if err := json.Unmarshal([]byte(body), &view); err != nil {
			t.Fatal(err)
		}
	}
	open(request("GET", "/api/studio/stage?variant="+v.ID, nil, 200))
	if view.Host == "" || view.Motion != "full" || len(view.Scenes) != 3 || view.Scenes[0].Show == nil || view.Revision == "" {
		t.Fatalf("%+v", view)
	}
	body := func(show map[string]any) map[string]any {
		return map[string]any{"variant_id": v.ID, "revision": view.Revision, "scene": 2, "show": show}
	}
	for name, show := range map[string]map[string]any{
		"command": {"type": "host", "emotion": "neutral", "command": "calc.exe"}, "svg": {"type": "scheme", "emotion": "neutral", "graphic": map[string]any{"kind": "title", "text": "<svg onload=x>"}},
		"path":  {"type": "scheme", "emotion": "neutral", "graphic": map[string]any{"kind": "object", "shape": "../../secret.png"}},
		"value": {"type": "scheme", "emotion": "neutral", "graphic": map[string]any{"kind": "number", "value": "900 000"}}, "type": {"type": "explode", "emotion": "neutral"},
	} {
		if code := do(t, s.Handler(), "PUT", "/api/studio/stage", body(show), nil).Code; code != 400 {
			t.Errorf("%s: %d", name, code)
		}
		if code := do(t, s.Handler(), "POST", "/api/studio/stage/frame", body(show), nil).Code; code != 400 {
			t.Errorf("frame %s: %d", name, code)
		}
	}
	good := body(map[string]any{"type": "host", "emotion": "curious", "pose": "point"})
	open(request("PUT", "/api/studio/stage", good, 200))
	if got := view.Scenes[1].Show; got.Type != staging.Host || got.Pose != "point" || got.By != staging.ByAuthor {
		t.Fatalf("%+v", got)
	}
	request("PUT", "/api/studio/stage", good, 409) // the revision before the change

	lock, err := db.AcquireDaemonLock(db.StageLockPath(s.opts.LockPath, db.StageProduce))
	if err != nil {
		t.Fatal(err)
	}
	request("PUT", "/api/studio/stage", body(map[string]any{"type": "host", "emotion": "curious"}), 409)
	lock.Release()

	other, err := store.CreateBrand(ctx, db.Brand{Slug: "other", Name: "Other", Language: "en-US", MarketCountry: "US", Niche: "space", TargetTimezone: "UTC"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for brand, want := range map[string]int{topic.BrandID: 1, other.ID: 0} {
		var list struct{ Videos []db.StageVideo }
		if err := json.Unmarshal([]byte(request("GET", "/api/studio/stage/videos?brand="+brand, nil, 200)), &list); err != nil || len(list.Videos) != want {
			t.Fatalf("%+v %v", list, err)
		}
	}
	request("GET", "/api/studio/stage?variant=../x", nil, 400)
}

// An order may ask for its own show. An impossible one adds no topic and starts nothing.
func TestOrderChoosesTheShow(t *testing.T) {
	s, request, topic, _ := workbench(t)
	ctx := context.Background()
	style, _, err := s.opts.Store.GetHostStyle(ctx, topic.BrandID)
	if err != nil {
		t.Fatal(err)
	}
	style.Mascot = ""
	if err := s.opts.Store.SetHostStyle(ctx, topic.BrandID, style, time.Now()); err != nil {
		t.Fatal(err)
	}
	before, _ := s.opts.Store.ListTopics(ctx)
	order := func(style, genre string) map[string]any {
		return map[string]any{"brand_id": topic.BrandID, "topic_query": "Fresh", "mode": "steps", "count": 1, "genre": genre, "show_style": style}
	}
	for _, body := range []map[string]any{order("host", "auto"), order("host", ""), order("3d", "auto")} {
		if msg := request("POST", "/api/videos/start", body, 400); !strings.Contains(msg, "стиль") {
			t.Fatal(msg)
		}
	}
	if after, _ := s.opts.Store.ListTopics(ctx); len(after) != len(before) {
		t.Fatal("a refused order has added a topic")
	}
}

// sendPicture posts an illustration the way the form does.
func sendPicture(t *testing.T, s *Server, topic, name string, raw []byte, kind, proof string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("kind", kind)
	_ = form.WriteField("proof", proof)
	part, _ := form.CreateFormFile("file", name)
	_, _ = part.Write(raw)
	_ = form.Close()
	req := httptest.NewRequest("POST", "/api/topics/"+topic+"/illustration", &body)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("X-Factory-UI", "1")
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func picture(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 640, 480))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7 % 251)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestIllustrationNeedsRightsAndAPicture(t *testing.T) {
	s, _, topic, _ := workbench(t)
	for name, c := range map[string]struct {
		file, kind, proof string
		raw               []byte
		want              int
	}{
		"no basis": {"a.png", "", "", picture(t), 400}, "denied": {"a.png", "denied", "", picture(t), 400}, "no proof": {"a.png", "license", "", picture(t), 400},
		"script": {"a.png", "own", "", []byte("<svg><script>1</script></svg>"), 400}, "extension": {"a.svg", "own", "", picture(t), 400}, "topic": {"a.png", "own", "", picture(t), 404},
	} {
		id := topic.ID
		if name == "topic" {
			id = "top_none"
		}
		if rec := sendPicture(t, s, id, c.file, c.raw, c.kind, c.proof); rec.Code != c.want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if shots, err := s.opts.Store.ListTopicShots(context.Background(), topic.ID); err != nil || len(shots) != 0 {
		t.Fatalf("%d %v", len(shots), err)
	}
}

// checkSoakIllustration imports one picture through the real local adapters.
func checkSoakIllustration(t *testing.T, s *Server, topic string) {
	t.Helper()
	rec := sendPicture(t, s, topic, "Station plan.png", picture(t), "contract", "Agreement 12")
	var sh db.TopicShot
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &sh) != nil {
		t.Fatalf("illustration: %d %s", rec.Code, rec.Body)
	}
	view, _, err := s.shotRights(context.Background(), sh.ID)
	if err != nil || !view.Permit.Allowed || sh.SourceURL != db.IllustrationSource || sh.DurationMs < 11000 {
		t.Fatalf("%+v %+v %v", view.Permit, sh, err)
	}
}
