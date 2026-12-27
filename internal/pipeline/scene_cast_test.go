package pipeline

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"farms/internal/db"
	"farms/internal/direction"
	"farms/internal/models"
	"farms/internal/monetize"
	"farms/internal/rights"
)

const freeTerms, freePage = "CC0 · https://creativecommons.org/publicdomain/zero/1.0/", "https://commons.wikimedia.org/wiki/File:"

// clip is one shot of a test library. scores are written into its still for the picture mock.
type clip struct {
	name   string
	ms     int64
	tags   []string
	page   string // empty: an archive with free terms
	terms  string
	used   int
	scores map[string]float64
	look   db.ShotLook
}

// library replaces the footage of the topic and returns the IDs by name.
func (f *moneyFarm) library(t *testing.T, clips ...clip) map[string]string {
	t.Helper()
	ctx := context.Background()
	dir := filepath.Join(f.Root, "data", "lib")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, c := range clips {
		sh := db.TopicShot{SourceURL: c.page, License: c.terms, SourceTitle: c.name, FilePath: filepath.Join(dir, c.name+".mp4"), DurationMs: c.ms, SHA256: c.name}
		if c.page == "" {
			sh.SourceURL, sh.License = freePage+strings.ReplaceAll(c.name, " ", "_"), freeTerms
		}
		if c.scores != nil {
			sh.ThumbPath = filepath.Join(dir, c.name+".jpg")
			raw, _ := json.Marshal(c.scores)
			if err := os.WriteFile(sh.ThumbPath, raw, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := f.Store.InsertTopicShots(ctx, f.topic.ID, []db.TopicShot{sh}, regressNow)
		if err != nil || len(rows) != 1 {
			t.Fatal(c.name, len(rows), err)
		}
		if err := f.Store.ApplyShotVerdicts(ctx, []db.ShotVerdict{{ShotID: rows[0].ID, Tags: c.tags, IsClean: true, Look: c.look}}); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Store.Writer().Exec("UPDATE topic_shots SET usage_count=? WHERE id=?", c.used, rows[0].ID); err != nil {
			t.Fatal(err)
		}
		out[c.name] = rows[0].ID
	}
	return out
}

// bridges are enough good shots for every scene of the mock story.
func bridges(n int) (out []clip) {
	for i := range n {
		out = append(out, clip{name: fmt.Sprintf("bridge %02d", i), ms: 4000, tags: []string{"city", "bridge"}})
	}
	return out
}

func (f *moneyFarm) board(t *testing.T, id string) (db.VariantView, topicStoryboard) {
	t.Helper()
	v, err := f.Store.GetVariantView(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(v.ScriptJSON), &sb); err != nil {
		t.Fatal(err)
	}
	return v, sb
}

// searches reads what the core asked the footage adapter for.
func (f *moneyFarm) searches(t *testing.T) (out []map[string]any) {
	t.Helper()
	file, err := os.Open(filepath.Join(f.Root, "scout.log"))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	for sc := bufio.NewScanner(file); sc.Scan(); {
		var p map[string]any
		if err := json.Unmarshal(sc.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func (f *moneyFarm) held(t *testing.T) string {
	t.Helper()
	gen, _, err := f.makeOrder(context.Background(), "boot", f.topic.ID, StoryOrder{Genre: "news", Preset: monetize.Short40, Hold: true})
	if err != nil {
		t.Fatal(err)
	}
	return gen.Created[0]
}

// A line about a closed road never gets a beach, a night city or a car, however close they are to each other.
func TestWrongFootageIsRefused(t *testing.T) {
	for name, withModel := range map[string]bool{"tags only": false, "picture model": true} {
		t.Run(name, func(t *testing.T) {
			m := newWriterMock()
			m.script = func(int) string {
				s := bridgeScenes()
				for i := range s {
					s[i]["visual"], s[i]["need"] = "closed road with traffic barriers", part{"kind": "illustration", "objects": []string{"traffic barrier"}, "similar": true}
				}
				return scriptReply(s)
			}
			f := textFarm(t, m)
			if withModel {
				writeTextAdapter(t, f.Root, "semantic_embed", models.RuntimeBinary)
			}
			f.library(t, clip{name: "beach", ms: 4000, tags: []string{"beach", "sunny"}, scores: map[string]float64{"*": .15}},
				clip{name: "night", ms: 4000, tags: []string{"night", "city"}, scores: map[string]float64{"*": .22}},
				clip{name: "car", ms: 4000, tags: []string{"car", "road"}, scores: map[string]float64{"*": .21}})
			t.Setenv("PIPE_SCOUT_EMPTY", "1")
			f.style(t, "shots")
			id := f.held(t)
			err := f.approve(t, id)
			v, sb := f.board(t, id)
			if err == nil || !strings.Contains(err.Error(), "немає придатного кадру для сцен 1, 2, 3, 4, 5, 6") || v.ErrorReason != err.Error() {
				t.Fatal(err, v.ErrorReason)
			}
			if !v.StoryboardHold || len(sb.ShotIDs) != 0 || sb.Scenes[0].Pick.State != sceneMissing || sb.Scenes[0].Pick.Reason == "" {
				t.Fatalf("%+v", sb.Scenes[0].Pick)
			}
			asked := f.searches(t)
			if len(asked) != makeScoutRounds {
				t.Fatal("the search is not limited", len(asked))
			}
			for _, p := range asked {
				raw := fmt.Sprint(p["targets"], p["sources"])
				if !strings.Contains(raw, "traffic") || !strings.Contains(raw, "commons") || strings.Contains(raw, "gameplay") || p["web_search"] != false {
					t.Fatal(raw, p["web_search"])
				}
			}
		})
	}
}

func TestPictureModelChoosesAndExplains(t *testing.T) {
	m := newWriterMock()
	f := textFarm(t, m)
	writeTextAdapter(t, f.Root, "semantic_embed", models.RuntimeBinary)
	good := func(name string, score float64) clip {
		return clip{name: name, ms: 9000, tags: []string{"bridge"}, scores: map[string]float64{"city bridge": score}}
	}
	ids := f.library(t, good("a", .30), good("b", .31), good("c", .29), good("d", .32), good("e", .28), good("spare", .275), good("spare2", .274), good("faint", .10),
		clip{name: "unknown rights", ms: 9000, tags: []string{"bridge"}, page: "https://youtu.be/zz", scores: map[string]float64{"city bridge": .40}},
		clip{name: "webcam", ms: 9000, tags: []string{"bridge"}, look: db.ShotLook{Found: []string{"webcam"}}, scores: map[string]float64{"city bridge": .40}},
		clip{name: "no still", ms: 9000, tags: []string{"bridge"}})
	id := f.held(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, sb := f.board(t, id)
	if v.Status != "REVIEW_BUFFER" || len(f.searches(t)) != 0 {
		t.Fatal(v.Status, "the library was enough")
	}
	for i, sc := range sb.Scenes {
		p := sc.Pick
		if p.By != byPicture || p.State != sceneOK || p.Score == nil || *p.Score < direction.Sure || !strings.Contains(p.Reason, "схожість") || p.Label != direction.Illustration {
			t.Fatalf("scene %d: %+v", i+1, p)
		}
		for _, bad := range []string{"faint", "unknown rights", "webcam"} {
			if p.Shot == ids[bad] || slices.Contains(p.Spare, ids[bad]) {
				t.Fatal(bad, "is used in scene", i+1)
			}
		}
	}
	for _, c := range repairManifest(t, v).Cuts {
		if c.Loop {
			t.Fatalf("a hidden loop: %+v", c)
		}
	}
	view, err := OpenScene(context.Background(), f.Store, f.Root, id, 1)
	if err != nil || len(view.Choices) != 11 || view.Choices[0].State != direction.Fits || view.Want <= view.Sec {
		t.Fatalf("%+v %v", view, err)
	}
	at := slices.IndexFunc(view.Choices, func(c SceneChoice) bool { return c.ShotID == ids["unknown rights"] })
	if c := view.Choices[at]; c.State != direction.Reject || c.Usable || c.Rights.Allowed || c.Reason == "" {
		t.Fatalf("%+v", c)
	}
}

func repairManifest(t *testing.T, v db.VariantView) (m renderManifest) {
	t.Helper()
	if err := json.Unmarshal([]byte(v.RenderManifest), &m); err != nil || len(m.Cuts) == 0 {
		t.Fatal(v.RenderManifest, err)
	}
	return m
}

// One permission opens the shots of a source, its withdrawal closes them before the voice reaches a render.
func TestRightsDecideBeforeEveryRender(t *testing.T) {
	ctx := context.Background()
	f := textFarm(t, newWriterMock())
	clips := bridges(14)
	for i := range clips {
		clips[i].page = "https://youtu.be/tour"
	}
	ids := f.library(t, clips...)
	t.Setenv("PIPE_SCOUT_EMPTY", "1")
	f.style(t, "shots")
	id := f.held(t)
	if err := f.approve(t, id); err == nil {
		t.Fatal("unknown rights were used")
	}
	if _, sb := f.board(t, id); !strings.Contains(sb.Scenes[0].Pick.Reason, "ліценз") {
		t.Fatalf("%+v", sb.Scenes[0].Pick)
	}
	one := ids["bridge 00"]
	if err := f.Store.SetFootageGrant(ctx, one, &rights.Grant{Kind: rights.Contract, Proof: "договір №7", Platforms: []string{"youtube"}}, regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err == nil {
		t.Fatal("the permission does not reach the channel of the brand")
	}
	if err := f.Store.SetFootageGrant(ctx, one, &rights.Grant{Kind: rights.Contract, Proof: "договір №7"}, regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, before := f.board(t, id)
	if err := f.Store.CheckFootage(ctx, id, "tiktok"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.SetFootageGrant(ctx, one, &rights.Grant{Kind: rights.Denied}, regressNow); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CheckFootage(ctx, id, "tiktok"); err == nil {
		t.Fatal("a withdrawn permission still publishes")
	}
	// A rebuild meets the withdrawal: the video goes back to its author, the text is untouched.
	if _, err := f.Store.Writer().Exec("UPDATE variants SET status='MUTATED',storyboard_hold=0 WHERE id=?", v.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.renderOne(ctx, "boot", id); err == nil || !strings.Contains(err.Error(), "немає придатного кадру") {
		t.Fatal(err)
	}
	v, after := f.board(t, id)
	if v.Status != "MUTATED" || !v.StoryboardHold || !slices.Equal(before.narration(), after.narration()) || len(after.ShotIDs) != 0 {
		t.Fatalf("%s %+v", v.Status, after.Scenes[0].Pick)
	}
}

// A changed shot costs neither a new text nor a new voice.
func TestOneSceneIsReplacedAlone(t *testing.T) {
	ctx := context.Background()
	m := newWriterMock()
	f := textFarm(t, m)
	ids := f.library(t, append(bridges(14), clip{name: "river", ms: 9000, tags: []string{"river"}}, clip{name: "closed", ms: 9000, tags: []string{"bridge"}, page: "https://youtu.be/x"})...)
	id := f.held(t)
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, before := f.board(t, id)
	calls := len(f.prompts)
	pick := func(revision, shot string) error {
		return PickShot(ctx, f.Store, f.Root, id, revision, 2, shot, false, regressNow.Add(1))
	}
	if pick("stale", ids["river"]) == nil || pick(StoryRevision(v), ids["closed"]) == nil || pick(StoryRevision(v), before.Scenes[0].Pick.Shot) == nil {
		t.Fatal("a stale, a closed or a repeated shot was accepted")
	}
	if err := pick(StoryRevision(v), ids["river"]); err != nil {
		t.Fatal(err)
	}
	if _, text := f.text(t, id); !text.Approved || text.TextOnly {
		t.Fatalf("%+v", text)
	}
	if err := f.approve(t, id); err != nil {
		t.Fatal(err)
	}
	v, after := f.board(t, id)
	if v.Status != "REVIEW_BUFFER" || after.Scenes[1].Pick.By != byAuthor || after.ShotIDs[1] != ids["river"] || !slices.Equal(before.narration(), after.narration()) || len(f.prompts) != calls {
		t.Fatalf("%s %+v", v.Status, after.Scenes[1].Pick)
	}
	for i := range after.Scenes {
		if i != 1 && after.ShotIDs[i] != before.ShotIDs[i] {
			t.Fatal("another scene has changed", i+1)
		}
	}
	voice, err := os.ReadFile(filepath.Join(f.Root, "temp", db.TopicSourceID(f.topic.ID), id, "tts.calls"))
	if err != nil || string(voice) != "." {
		t.Fatal("the voice was made again", string(voice), err)
	}
	// An edited line keeps its shot, but a person has to look at it again.
	editor, err := OpenStory(ctx, f.Store, id)
	if err != nil {
		t.Fatal(err)
	}
	edit := editor.Edit
	edit.Scenes[2].Narration = "By the river park the GTA 6 posters show the way, so you cannot miss the tour in Lantern."
	plan, err := editor.Prepare(f.Root, edit)
	if err != nil {
		t.Fatal(err)
	}
	var sb topicStoryboard
	if err := json.Unmarshal([]byte(plan.raw), &sb); err != nil || sb.Scenes[2].Pick.State != sceneReview || sb.Scenes[1].Pick.State != sceneOK {
		t.Fatalf("%+v %v", sb.Scenes[2].Pick, err)
	}
	edit.Scenes[2].ShotID = ids["closed"]
	if _, err := editor.Prepare(f.Root, edit); err == nil || !strings.Contains(err.Error(), "сцена 3") {
		t.Fatal(err)
	}
}
