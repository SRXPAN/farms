package replication

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/internal/monetize"
	"farms/internal/rights"
	"farms/internal/staging"
)

// A clone of a matched video keeps the reason, the label and the spare shots of every scene, and asks for
// the permission of its own brand.
func TestCloneCarriesTheChoicesAndTheRights(t *testing.T) {
	ctx := context.Background()
	root, store, gate, now := setupTestEnv(t)
	src, err := store.CreateBrand(ctx, db.Brand{Slug: "src-en", Name: "Source", Niche: "tech", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC", VoiceID: "en-US-AndrewNeural"}, now)
	mustOK(t, err)
	es, err := store.CreateBrand(ctx, db.Brand{Slug: "tgt-es", Name: "Target", Niche: "tech", Language: "es-ES", MarketCountry: "ES", TargetTimezone: "UTC", VoiceID: "es-ES-AlvaroNeural"}, now)
	mustOK(t, err)
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: src.ID, Platform: "youtube", Handle: "@src"}, now)
	mustOK(t, err)
	_, err = store.CreateAccount(ctx, db.PlatformAccount{BrandID: es.ID, Platform: "tiktok", Handle: "@es"}, now)
	mustOK(t, err)
	topic, shots, pub := seedSourceHit(t, ctx, store, root, src.ID, acc.ID, "Old bridge", "Angle", 7000, now.Add(-36*time.Hour))

	spare, err := store.InsertTopicShots(ctx, topic.ID, []db.TopicShot{{FilePath: shots[0].FilePath + ".spare.mp4", DurationMs: 2500, SourceURL: "https://youtu.be/src123", SHA256: "ff"}}, now)
	mustOK(t, err)
	mustOK(t, writeShot(spare[0].FilePath))
	mustOK(t, store.ApplyShotVerdicts(ctx, []db.ShotVerdict{{ShotID: spare[0].ID, IsClean: true, Tags: []string{"bridge"}}}))
	v, err := store.GetVariantView(ctx, pub.VariantID)
	mustOK(t, err)
	var sb storyboard
	mustOK(t, json.Unmarshal([]byte(v.ScriptJSON), &sb))
	for i := range sb.Scenes {
		sb.Scenes[i].Visual, sb.Scenes[i].Need = "old bridge", json.RawMessage(`{"kind":"archive","similar":true}`)
		sb.Scenes[i].Pick = scenePick{"shot": sb.ShotIDs[i], "state": "ok", "by": "picture", "label": "archive", "year": "1911", "reason": "той самий міст"}
	}
	sb.Scenes[0].Pick["spare"] = []string{spare[0].ID}
	raw, _ := json.Marshal(sb)
	_, err = store.Writer().Exec("UPDATE variants SET script_json=? WHERE id=?", string(raw), v.ID)
	mustOK(t, err)

	client, calls := mockLLMClient(t, func(prompt string, _ int32) string {
		if strings.Contains(prompt, "той самий міст") || strings.Contains(prompt, shots[0].ID) {
			t.Error("the translator got the choice of the pictures")
		}
		return spanishJSON("Ángulo ES")
	})
	svc := &Service{Root: root, Store: store, LLM: client, Sanity: gate, Now: func() time.Time { return now }}
	refused := func(why string) {
		t.Helper()
		if _, err := svc.ClonePublication(ctx, pub.ID, es.ID); err == nil || !strings.Contains(err.Error(), why) || calls.Load() != 0 {
			t.Fatal(err, calls.Load())
		}
	}
	// The permission of the first brand and a permission for another platform say nothing about TikTok here.
	mustOK(t, store.SetFootageGrant(ctx, shots[0].ID, &rights.Grant{Kind: rights.Own}, now))
	refused("Viral Clip")
	allow := func(g rights.Grant) {
		t.Helper()
		_, err := store.Writer().Exec(`INSERT INTO footage_rights(rights_key,brand_id,kind,proof,platforms,updated_at)
 SELECT rights_key,?,?,'letter 7',?,updated_at FROM footage_rights WHERE brand_id=? ON CONFLICT(brand_id,rights_key) DO UPDATE SET platforms=excluded.platforms`,
			es.ID, g.Kind, mustJSON(append([]string{}, g.Platforms...)), src.ID)
		mustOK(t, err)
	}
	allow(rights.Grant{Kind: rights.Contract, Platforms: []string{"youtube"}})
	refused("youtube")
	allow(rights.Grant{Kind: rights.Contract})
	res, err := svc.ClonePublication(ctx, pub.ID, es.ID)
	if err != nil || calls.Load() != 1 {
		t.Fatal(err, calls.Load())
	}
	clone, err := store.GetVariantView(ctx, res.TargetVariantID)
	mustOK(t, err)
	var out storyboard
	mustOK(t, json.Unmarshal([]byte(clone.ScriptJSON), &out))
	for i, sc := range out.Scenes {
		if sc.Pick["shot"] != out.ShotIDs[i] || out.ShotIDs[i] == sb.ShotIDs[i] || sc.Pick["label"] != "archive" || sc.Pick["year"] != "1911" || len(sc.Need) == 0 || sc.Visual == "" {
			t.Fatalf("%d %+v", i+1, sc)
		}
	}
	list := out.Scenes[0].Pick.spare()
	copied, err := store.GetTopicShot(ctx, list[0])
	if err != nil || len(list) != 1 || copied.TopicID != res.TargetTopicID || copied.SHA256 != "ff" {
		t.Fatalf("%v %+v %v", list, copied, err)
	}
	mustOK(t, store.CheckFootage(ctx, clone.ID, "tiktok"))
}

// A longer clone never shows one shot twice: a scene is split only when it has a spare shot of its own.
func TestFittedScenesTakeTheirOwnSpares(t *testing.T) {
	ctx := context.Background()
	root, store, _, now := setupTestEnv(t)
	b, err := store.CreateBrand(ctx, db.Brand{Slug: "b", Name: "B", Niche: "n", Language: "en-US", MarketCountry: "US", TargetTimezone: "UTC"}, now)
	mustOK(t, err)
	acc, err := store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "youtube", Handle: "@b"}, now)
	mustOK(t, err)
	topic, shots, _ := seedSourceHit(t, ctx, store, root, b.ID, acc.ID, "Bridge", "A", 0, now)
	var sb storyboard
	for i, sh := range shots[:4] {
		sb.ShotIDs = append(sb.ShotIDs, sh.ID)
		sb.Scenes = append(sb.Scenes, storyScene{Narration: "one two three four", Shot: i + 1, Pick: scenePick{"shot": sh.ID}})
	}
	svc := &Service{Root: root, Store: store}
	preset := monetize.Preset{MinScenes: 5, MaxScenes: 6}
	if _, err := svc.fitScenes(ctx, topic.ID, sb, preset); err == nil || !strings.Contains(err.Error(), "двічі") {
		t.Fatal(err)
	}
	for i := range sb.Scenes {
		sb.Scenes[i].Pick["spare"] = []any{shots[4].ID, shots[5].ID}
	}
	long, err := svc.fitScenes(ctx, topic.ID, sb, preset)
	if err != nil || len(long.Scenes) != 5 || !slices.Contains(long.ShotIDs, shots[4].ID) {
		t.Fatalf("%+v %v", long.ShotIDs, err)
	}
	short, err := svc.fitScenes(ctx, topic.ID, sb, monetize.Preset{MinScenes: 1, MaxScenes: 2})
	if err != nil || len(short.Scenes) != 2 || !slices.Contains(short.Scenes[0].Pick.spare(), shots[1].ID) {
		t.Fatalf("%+v %v", short.Scenes, err)
	}
}

// The guest and the words of a drawing stay with the first language, a bare number and the plan go on.
func TestCarriedShow(t *testing.T) {
	number := &staging.Show{Type: staging.Scheme, Must: true, By: staging.ByAuthor, Graphic: &staging.Graphic{Kind: staging.Number, Value: "09:00–12:00", Text: "інший маршрут"}}
	route := &staging.Show{Type: staging.Scheme, Graphic: &staging.Graphic{Kind: staging.Route}}
	talk := &staging.Show{Type: staging.Dialogue, Turns: []staging.Turn{{Who: "a", Text: "Hi"}, {Who: "b", Text: "Hello"}}}
	if carried(nil, false) != nil {
		t.Fatal("a scene without a plan got one")
	}
	if s := carried(number, false); s.Type != staging.Scheme || !s.Must || s.By != staging.ByAuthor || s.Graphic.Value != "09:00–12:00" || s.Graphic.Text != "" {
		t.Fatalf("number: %+v %+v", s, s.Graphic)
	}
	if s := carried(route, false); s.Type != staging.Host || s.Graphic != nil {
		t.Fatalf("route: %+v", s)
	}
	if s := carried(route, true); s.Type != staging.Scheme || s.Graphic == nil {
		t.Fatalf("same language: %+v", s)
	}
	if s := carried(talk, true); s.Type != staging.Host || s.Turns != nil {
		t.Fatalf("dialogue: %+v", s)
	}
	if number.Graphic.Text == "" || talk.Type != staging.Dialogue {
		t.Fatal("the first video was changed")
	}
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func writeShot(path string) error { return os.WriteFile(path, []byte("mp4"), 0o600) }
