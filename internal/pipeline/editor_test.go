package pipeline

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"farms/internal/db"
)

func testRenderEdit(t *testing.T, e *Engine, ids []string) {
	ctx := context.Background()
	editor, err := OpenStory(ctx, e.Store, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	bad := editor.Edit
	bad.Caption += " https://example.com"
	if _, err := editor.Prepare(e.Root, bad); err == nil {
		t.Fatal("organic edit accepted a link")
	}
	edit := editor.Edit
	edit.Hook = "The city and its streets are changing"
	edit.Scenes[0].ShotID, edit.Scenes[1].ShotID = edit.Scenes[1].ShotID, edit.Scenes[0].ShotID
	edit.Scenes[0].Narration = "the old city is alive and you can feel it in every street of the map"
	plan, err := editor.Prepare(e.Root, edit)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := e.renderEdit(ctx, "edit-boot", plan)
	if err != nil || sum.VariantsRendered != 1 || sum.PublicationsExported != 0 {
		t.Fatal(sum, err)
	}
	v, err := e.Store.GetVariantView(ctx, ids[0])
	if err != nil || v.Status != "READY" || v.PubID != "" {
		t.Fatal(v.Status, err)
	}
	var manifest renderManifest
	if err = json.Unmarshal([]byte(v.RenderManifest), &manifest); err != nil || manifest.Voice != "en_demo" || manifest.Model != "m" || manifest.Engine != "piper" || manifest.Encoder != "libx264" || len(manifest.Cuts) < len(edit.Scenes) || manifest.Cuts[0].Shot != edit.Scenes[0].ShotID {
		t.Fatal(err, v.RenderManifest)
	}
	var end, frame int64
	for _, cut := range manifest.Cuts {
		if cut.Start != end || cut.First != frame || cut.End <= end || cut.Limit <= frame {
			t.Fatal(cut)
		}
		end, frame = cut.End, cut.Limit
	}
	if end != manifest.ExpectedMs || frame != frameAt(end) {
		t.Fatal(end, frame)
	}
	other, err := e.Store.GetVariantView(ctx, ids[1])
	if err != nil || other.Status != "MUTATED" || other.VideoPath != nil {
		t.Fatal("unrelated variant rendered", err)
	}
	req := readRequest(t, filepath.Join(e.Root, "temp", db.TopicSourceID(plan.topic), v.ID, "request.json"))
	first := req["scenes"].([]any)[0].(map[string]any)
	shot, err := e.Store.GetTopicShot(ctx, edit.Scenes[0].ShotID)
	if err != nil || req["mode"] != "multi_scene" || req["hook_text"] != edit.Hook || first["shot_path"] != shot.FilePath {
		t.Fatal("wrong montage", err)
	}
	if _, err = e.renderEdit(ctx, "stale", plan); err == nil {
		t.Fatal("stale edit applied")
	}
}
