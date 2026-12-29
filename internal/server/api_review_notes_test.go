package server

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/db"
)

func (f planFarm) notes(video string) db.VariantReviewNote {
	f.t.Helper()
	var n db.VariantReviewNote
	f.call("GET", "/api/variants/"+f.videos[video]+"/notes", nil, 200, &n)
	return n
}

func TestNotesAreSavedOnlyOverWhatThePersonHasSeen(t *testing.T) {
	f := newPlanFarm(t)
	path := "/api/variants/" + f.videos["k1"] + "/notes"
	seen := f.notes("k1")
	if seen.Revision == "" || seen.UpdatedAt != "" {
		t.Fatalf("a video without notes: %+v", seen)
	}
	body := func(revision, base, text string) map[string]any {
		return map[string]any{"revision": revision, "base": base, "cues": []map[string]any{{"start": 0, "end": 1, "text": text}}, "bookmarks": []int{0}, "checks": []bool{true, false, false}}
	}
	var first db.VariantReviewNote
	f.call("PUT", path, body(seen.Revision, "", "мій текст"), 200, &first)
	if first.UpdatedAt == "" {
		t.Fatal("the answer names the save the next one goes over")
	}
	// Another window still shows the empty state: its save is a conflict and changes nothing.
	f.call("PUT", path, body(seen.Revision, "", "чужий текст"), 409, nil)
	if got := f.notes("k1"); !strings.Contains(got.CuesJSON, "мій текст") {
		t.Fatalf("a stale window wrote over the notes: %s", got.CuesJSON)
	}
	f.call("PUT", path, body(first.Revision, first.UpdatedAt, "другий"), 200, nil)

	// An approval or a post does not change the picture and the sound, so the notes stay.
	f.exec("UPDATE variants SET status='REVIEW_BUFFER',updated_at='2031-01-01T00:00:00Z' WHERE id=?", f.videos["k1"])
	if got := f.notes("k1"); !strings.Contains(got.CuesJSON, "другий") {
		t.Fatal("the notes are lost after a change of the state")
	}
	// Another text is another revision: the old window may not write into it.
	f.exec(`UPDATE variants SET script_json='{"caption_text":"New"}' WHERE id=?`, f.videos["k1"])
	f.call("PUT", path, body(first.Revision, first.UpdatedAt, "старе"), 409, nil)
	if got := f.notes("k1"); got.UpdatedAt != "" || got.CuesJSON != "[]" {
		t.Fatalf("a new cut starts with clean notes: %+v", got)
	}
	for _, neighbour := range []string{"k2", "n1"} {
		if got := f.notes(neighbour); got.CuesJSON != "[]" {
			t.Fatalf("the notes leaked into %s", neighbour)
		}
	}
}

func TestNotesWithoutAVersionOrShapeAreRefused(t *testing.T) {
	f := newPlanFarm(t)
	path, seen := "/api/variants/"+f.videos["k1"]+"/notes", f.notes("k1")
	good := func() map[string]any {
		return map[string]any{"revision": seen.Revision, "base": "", "cues": []any{map[string]any{"start": 0, "end": 1, "text": "слово"}}, "bookmarks": []any{0}, "checks": []any{true, false, true}}
	}
	for name, spoil := range map[string]func(map[string]any){
		"no base":           func(b map[string]any) { delete(b, "base") },
		"no revision":       func(b map[string]any) { delete(b, "revision") },
		"cues are text":     func(b map[string]any) { b["cues"] = "слово" },
		"cue without order": func(b map[string]any) { b["cues"] = []any{map[string]any{"start": 5, "end": 1, "text": "слово"}} },
		"broken bytes": func(b map[string]any) {
			b["cues"] = []any{map[string]any{"start": 0, "end": 1, "text": "\ufffd\ufffd"}}
		},
		"bookmark of no cue": func(b map[string]any) { b["bookmarks"] = []any{7} },
		"bookmark is a word": func(b map[string]any) { b["bookmarks"] = []any{"0"} },
		"two checks":         func(b map[string]any) { b["checks"] = []any{true, false} },
	} {
		body := good()
		spoil(body)
		if msg := f.call("PUT", path, body, 400, nil); !strings.Contains(msg, "error") {
			t.Fatalf("%s: %s", name, msg)
		}
	}
	if got := f.notes("k1"); got.UpdatedAt != "" {
		t.Fatalf("a refused save wrote something: %+v", got)
	}
	f.call("PUT", path, good(), 200, nil)
}

// wav is one second of silence and one of sound.
func wav(t *testing.T, path string) {
	t.Helper()
	const rate = 8000
	var b bytes.Buffer
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, uint32(36+rate*4))
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, struct {
		Size          uint32
		Format, Ch    uint16
		Rate, PerSec  uint32
		Align, Sample uint16
	}{16, 1, 1, rate, rate * 2, 2, 16})
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, uint32(rate*4))
	for i := range rate * 2 {
		v := int16(0)
		if i >= rate {
			v = int16(20000 * (1 - 2*(i%2)))
		}
		_ = binary.Write(&b, binary.LittleEndian, v)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWaveIsMeasuredFromTheFileOrRefused(t *testing.T) {
	f := newPlanFarm(t)
	// The seeded «mp4» holds no sound at all.
	if msg := f.call("GET", "/api/variants/"+f.videos["k1"]+"/wave", nil, 200, nil); !strings.Contains(msg, `"peaks":[]`) || !strings.Contains(msg, "не вдалося") {
		t.Fatalf("no sound means no wave: %s", msg)
	}
	path := filepath.Join(f.root, "temp", f.videos["k2"], "sound.wav")
	wav(t, path)
	f.exec("UPDATE variants SET video_path=? WHERE id=?", path, f.videos["k2"])
	var got struct {
		Peaks []float64
		MS    int64 `json:"duration_ms"`
	}
	f.call("GET", "/api/variants/"+f.videos["k2"]+"/wave", nil, 200, &got)
	n := len(got.Peaks)
	if n < 10 || got.MS < 1900 || got.MS > 2100 || got.Peaks[n/4] > .01 || got.Peaks[n*3/4] < .3 {
		t.Fatalf("silence, then sound: %d peaks, %d ms", n, got.MS)
	}
}

func coverJPG(t *testing.T, shade uint8) (string, []byte) {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 8, 8))
	for i := range img.Pix {
		img.Pix[i] = color.Gray{Y: shade}.Y
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b.Bytes()), b.Bytes()
}

// cover reads the picture the screen shows, nil when there is none.
func (f planFarm) cover(video string) []byte {
	f.t.Helper()
	rec := do(f.t, f.s.Handler(), "GET", "/media/variant/"+f.videos[video]+"/cover", nil, nil)
	if rec.Code != 200 {
		return nil
	}
	return rec.Body.Bytes()
}

func TestFirstCoverIsAppliedAndTakenBack(t *testing.T) {
	f := newPlanFarm(t)
	id := f.videos["k1"]
	red, redRaw := coverJPG(t, 40)
	blue, blueRaw := coverJPG(t, 200)
	apply := func(video, data string, status int) string {
		return f.call("POST", "/api/variants/"+f.videos[video]+"/cover-export", map[string]any{"data_url": data, "title": "T", "apply": true}, status, nil)
	}
	back := func(status int) string {
		return f.call("POST", "/api/variants/"+id+"/cover-revert", nil, status, nil)
	}
	if f.cover("k1") != nil {
		t.Fatal("the video must start without a cover")
	}
	back(409) // there is nothing to go back to
	apply("k1", red, 200)
	if !bytes.Equal(f.cover("k1"), redRaw) {
		t.Fatal("the first cover is not shown")
	}
	apply("k1", blue, 200)
	back(200)
	if !bytes.Equal(f.cover("k1"), redRaw) {
		t.Fatal("the previous cover did not come back")
	}
	back(200)
	if !bytes.Equal(f.cover("k1"), blueRaw) {
		t.Fatal("the cover taken away must stay reachable")
	}
	for _, neighbour := range []string{"k2", "n1"} {
		if f.cover(neighbour) != nil {
			t.Fatalf("the cover leaked into %s", neighbour)
		}
	}

	// Back from the very first cover means no cover again.
	id = f.videos["n1"]
	apply("n1", red, 200)
	if msg := back(200); !strings.Contains(msg, `"has_cover":false`) || f.cover("n1") != nil {
		t.Fatalf("the first cover must be removable: %s", msg)
	}

	// The present cover cannot be kept: nothing changes and the answer is an error.
	blocked := filepath.Join(f.root, "data", "revisions", f.videos["k2"])
	if err := os.MkdirAll(filepath.Dir(blocked), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	apply("k2", red, 409)
	if f.cover("k2") != nil {
		t.Fatal("a refused cover is shown")
	}
	// No video, no cover.
	if err := os.Remove(filepath.Join(f.root, "temp", f.videos["n2"], "video.mp4")); err != nil {
		t.Fatal(err)
	}
	apply("n2", red, 409)
}

func TestSeparateJPGLeavesTheCoverAlone(t *testing.T) {
	f := newPlanFarm(t)
	data, raw := coverJPG(t, 90)
	folder := t.TempDir()
	body := map[string]any{"data_url": data, "title": "Ранок", "folder": folder}
	var one, two struct {
		Saved   string
		Applied bool
	}
	f.call("POST", "/api/variants/"+f.videos["k1"]+"/cover-export", body, 200, &one)
	f.call("POST", "/api/variants/"+f.videos["k1"]+"/cover-export", body, 200, &two)
	if got, err := os.ReadFile(one.Saved); err != nil || !bytes.Equal(got, raw) || one.Saved == two.Saved || one.Applied {
		t.Fatalf("separate files: %+v %+v %v", one, two, err)
	}
	if f.cover("k1") != nil {
		t.Fatal("a separate JPG must not become the cover")
	}
}
