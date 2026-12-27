package db

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"farms/internal/speech"
)

func TestSpeechStyleKeepsOtherChanges(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	patch := func(raw string) error {
		return s.ApplyStudioPatch(ctx, b.ID, StudioPatch{Speech: json.RawMessage(raw)}, now)
	}
	read := func() SpeechStyle {
		t.Helper()
		v, err := s.GetSpeechStyle(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if got := read(); !reflect.DeepEqual(got, DefaultSpeechStyle()) {
		t.Fatalf("no row: %+v", got)
	}
	if err := s.SetStudioU3(ctx, b.ID, DefaultStudioU3(), now); err != nil {
		t.Fatal(err)
	}
	if got := read(); !reflect.DeepEqual(got, DefaultSpeechStyle()) {
		t.Fatalf("defaults of the columns: %+v", got)
	}
	if err := patch(`{"pronunciation":[{"word":"Rockstar","say":"Рокстар"},{"word":"GTA","say":"джи ті ей"}],"guest_voice_id":" guest "}`); err != nil {
		t.Fatal(err)
	}
	if err := patch(`{"voice_mode":"lines","voice_check":true}`); err != nil {
		t.Fatal(err)
	}
	want := SpeechStyle{Pronunciation: []speech.Entry{{Word: "Rockstar", Say: "Рокстар"}, {Word: "GTA", Say: "джи ті ей"}}, GuestVoiceID: "guest", Mode: "lines", Roles: true, Check: true}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	for _, bad := range []string{`{"voice_mode":"sung"}`, `{"voice_roles":3}`, `{"pronunciation":[{"word":"","say":"x"}]}`, `{"pronunciation":"x"}`, `[]`} {
		if patch(bad) == nil {
			t.Errorf("%s must be refused", bad)
		}
	}
	// Every other form of the studio writes the same row and must leave the voice alone.
	if err := s.SetStudioBrand(ctx, b.ID, DefaultStudioBrand(), now); err != nil {
		t.Fatal(err)
	}
	if err := s.SetHostStyle(ctx, b.ID, DefaultHostStyle(), now); err != nil {
		t.Fatal(err)
	}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Fatalf("another form has reset the voice: %+v", got)
	}
	if err := patch(`{"pronunciation":[]}`); err != nil || len(read().Pronunciation) != 0 {
		t.Fatal("a shorter dictionary must replace the old one", err)
	}
}

func TestReopenRenderForgetsTheOldMontage(t *testing.T) {
	s, b := openTopicStore(t)
	ctx, now := context.Background(), time.Now()
	topic, err := s.CreateTopic(ctx, b.ID, "Reopen", []string{"q"}, now)
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.CreateStoryboard(ctx, topic, Storyboard{Script: `{"topic_id":"` + topic.ID + `"}`, AngleTitle: "a", Preset: "short_40s"}, now)
	if err != nil {
		t.Fatal(err)
	}
	read := func() VariantView {
		t.Helper()
		got, err := s.GetVariantView(ctx, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if s.ReopenRender(ctx, read().Variant, now) == nil {
		t.Fatal("a video that was never made cannot be made again")
	}
	if _, err := s.writer.ExecContext(ctx, `UPDATE variants SET status='READY',storyboard_hold=0,video_path='old.mp4',qc_status='PASSED',qc_report='{"a":1}',render_manifest='{"b":1}',duration_sec=40 WHERE id=?`, v.ID); err != nil {
		t.Fatal(err)
	}
	old := read().Variant
	stale := old
	stale.UpdatedAt = FormatTime(now.Add(-time.Hour))
	if s.ReopenRender(ctx, stale, now) == nil {
		t.Fatal("an older look at the video must not reopen it")
	}
	if err := s.ReopenRender(ctx, old, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.Status != "MUTATED" || got.VideoPath != nil || got.DurationSec != nil || got.QCStatus != QCPending || got.QCReport != "{}" || got.RenderManifest != "{}" || got.ScriptJSON != old.ScriptJSON {
		t.Fatalf("%+v", got)
	}
	if s.ReopenRender(ctx, old, now) == nil {
		t.Fatal("the second click must do nothing")
	}
}
