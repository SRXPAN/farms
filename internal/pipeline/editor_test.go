package pipeline

import (
	"context"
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
