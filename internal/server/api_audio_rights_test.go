package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"farms/internal/audioassets"
)

type fakeNet func(*http.Request) *http.Response

func (f fakeNet) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestAudioRightsAndFreeImport(t *testing.T) {
	s, _, root := newTestServer(t)
	h := s.Handler()
	page := `{"query":{"pages":[{"title":"File:Night Drive.ogg","index":1,"imageinfo":[{"size":5,"duration":90,
	 "url":"https://upload.wikimedia.org/a/Night_Drive.ogg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Night_Drive.ogg",
	 "extmetadata":{"License":{"value":"cc0"},"Artist":{"value":"<b>Ann</b>"}}}]}]}}`
	s.free.HTTP.Transport = fakeNet(func(r *http.Request) *http.Response {
		body := page
		if r.URL.Host == "upload.wikimedia.org" {
			body = "audio"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
	})
	if rec := do(t, h, "GET", "/api/free-audio?kind=music&q=night", nil, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"Ann"`) {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec := do(t, h, "GET", "/media/free-audio?title=File:Night%20Drive.ogg", nil, nil); rec.Code != 200 || rec.Body.String() != "audio" {
		t.Fatal(rec.Code, rec.Body)
	}
	add := map[string]string{"kind": "music", "title": "File:Night Drive.ogg"}
	if rec := do(t, h, "POST", "/api/free-audio", add, nil); rec.Code != 201 {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec := do(t, h, "POST", "/api/free-audio", add, nil); rec.Code != 409 {
		t.Fatal("the same track was added twice", rec.Code)
	}
	if uses, err := audioassets.Choose(root, "v", []string{"music"}, "tiktok"); err != nil || len(uses) != 1 {
		t.Fatal("the imported track must be usable at once", uses, err)
	}

	// An own upload is used only after the owner confirms the rights.
	if err := os.WriteFile(filepath.Join(root, "data", "assets", "sfx", "hit.wav"), []byte("x"), 0o600); err != nil {
		if err = os.MkdirAll(filepath.Join(root, "data", "assets", "sfx"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(root, "data", "assets", "sfx", "hit.wav"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rights := func() any {
		var list struct {
			Files []map[string]any `json:"files"`
		}
		rec := do(t, h, "GET", "/api/assets/sfx", nil, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Files) != 1 {
			t.Fatal(rec.Body, err)
		}
		return list.Files[0]["rights"]
	}
	if rights() != nil {
		t.Fatal("rights before confirmation")
	}
	grant := map[string]any{"license": "youtube_audio_library", "title": "Hit"}
	if rec := do(t, h, "POST", "/api/assets/sfx/hit.wav/rights", grant, nil); rec.Code != 400 {
		t.Fatal("saved without confirmation", rec.Code)
	}
	grant["confirmed"] = true
	if rec := do(t, h, "POST", "/api/assets/sfx/hit.wav/rights", grant, nil); rec.Code != 200 || rights() == nil {
		t.Fatal(rec.Code, rec.Body)
	}
	if rec := do(t, h, "DELETE", "/api/assets/sfx/hit.wav/rights", nil, nil); rec.Code != 200 || rights() != nil {
		t.Fatal(rec.Code, rec.Body)
	}
}
