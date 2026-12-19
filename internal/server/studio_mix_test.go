package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
)

func TestStudioMixShape(t *testing.T) {
	for _, raw := range [][]byte{nil, {}, make([]byte, 49)} {
		if _, err := mixWAV(raw); err == nil {
			t.Errorf("accepted %d invalid bytes", len(raw))
		}
	}
	pcm := make([]byte, 48000)
	binary.LittleEndian.PutUint16(pcm[0:2], 16384)
	track, err := mixWAV(pcm)
	if err != nil {
		t.Fatal(err)
	}
	if len(track.peaks) != peakBuckets || track.ms != 1000 || track.peaks[0] != .5 || track.peaks[1] != 0 ||
		int(binary.LittleEndian.Uint32(track.wav[4:])) != len(track.wav)-8 ||
		int(binary.LittleEndian.Uint32(track.wav[40:])) != len(pcm) || !bytes.Equal(track.wav[44:], pcm) {
		t.Fatalf("unexpected WAV, length %d, ms %d", len(track.wav), track.ms)
	}
}

func checkVoicePriority(t *testing.T, ctx context.Context, s *Server, store *db.Store, root string, film db.VariantView) {
	t.Helper()
	now := time.Now().Add(-time.Hour)
	topic, err := store.CreateTopic(ctx, film.BrandID, "Night", nil, now)
	if err != nil {
		t.Fatal(err)
	}
	old, err := store.CreateTopicVideo(ctx, topic, "", `{"scenes":[{"narration":"Earlier"}]}`, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Writer().Exec(`UPDATE variants SET recipe_id=?, script_json=? WHERE id=?`,
		db.TopicRecipeID, `{"scenes":[{"narration":"Latest"}]}`, film.ID); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "temp", db.TopicSourceID(topic.ID), old.ID, "narration.wav")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	writeStudioTone(t, path)
	for _, want := range []struct{ id, kind string }{
		{old.ID, "narration"}, {film.ID, "mix"},
	} {
		script, voice, err := s.latestVoice(ctx, film.BrandID)
		if err != nil || script == nil || script.VariantID != film.ID || voice == nil ||
			voice.VariantID != want.id || voice.Kind != want.kind || len(voice.Peaks) != peakBuckets {
			t.Fatalf("want %s, got script=%+v voice=%+v err=%v", want.kind, script, voice, err)
		}
		if want.kind == "narration" {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestStudioMixUsesRealAudioAndGuardsRanges(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("requires ffmpeg in PATH")
	}
	s, store, root := newTestServer(t)
	path := filepath.Join(root, "temp", "film", "video.mp4")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=frequency=400:duration=1",
		"-f", "lavfi", "-i", "color=size=48x48:duration=1", "-c:v", "mpeg4", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture: %v %s", err, out)
	}
	id := seedVariantWithVideo(t, store, path)
	v, err := store.GetVariantView(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, donor, err := s.latestVoice(ctx, v.BrandID); err != nil || donor != nil {
		t.Fatalf("donor dialogue leaked into voice studio: %+v %v", donor, err)
	}
	checkVoicePriority(t, ctx, s, store, root, v)
	m := s.recording(ctx, v)
	if m.Kind != "mix" || m.VADKnown || m.DurationMs < 950 || m.DurationMs > 1100 || len(m.Peaks) != peakBuckets || m.Audio != "/media/studio/mix/"+id {
		t.Fatalf("soundtrack unavailable: %s %d", m.Kind, m.DurationMs)
	}
	h := s.Handler()
	rec := do(t, h, "GET", m.Audio, nil, func(r *http.Request) { r.Header.Set("Range", "bytes=0-11") })
	if rec.Code != 206 || rec.Header().Get("Content-Type") != "audio/wav" || len(rec.Body.Bytes()) != 12 ||
		string(rec.Body.Bytes()[:4]) != "RIFF" || string(rec.Body.Bytes()[8:]) != "WAVE" {
		t.Fatalf("bad playback range: %d %v", rec.Code, rec.Header())
	}
	if err := os.WriteFile(path, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	if r := do(t, h, "GET", m.Audio, nil, nil); r.Code != http.StatusNotFound {
		t.Errorf("stale audio returned: %d", r.Code)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if r := do(t, h, "GET", m.Audio, nil, nil); r.Code != http.StatusNotFound {
		t.Errorf("retired video returned: %d", r.Code)
	}
	if _, err := s.soundtrack(ctx, s.opts.EnvPath); err == nil {
		t.Fatal("read outside media directories")
	}
}
