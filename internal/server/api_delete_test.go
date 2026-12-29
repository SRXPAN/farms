package server

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"farms/internal/db"
)

func TestDeleteVideoRemovesFilesAndRespectsRunningWork(t *testing.T) {
	srv, store, root := newTestServer(t)
	id := seedVariantWithVideo(t, store, "video.mp4")
	v, err := store.GetVariantView(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	clip, err := store.GetClip(context.Background(), v.ClipID)
	if err != nil {
		t.Fatal(err)
	}
	mine, other := filepath.Join(root, "temp", clip.SourceID, id), filepath.Join(root, "temp", clip.SourceID, "var_other")
	kept, foreign := filepath.Join(root, "data", "revisions", id, "rev_1"), filepath.Join(root, "data", "revisions", "var_other", "rev_1")
	for _, dir := range []string{mine, other, kept, foreign} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "video.mp4"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := db.AcquireDaemonLock(db.StageLockPath(srv.opts.LockPath, db.StageProduce))
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(t, srv.Handler(), "DELETE", "/api/variants/"+id, nil, nil); rec.Code != http.StatusConflict {
		t.Fatalf("during production: %d %s", rec.Code, rec.Body)
	}
	lock.Release()
	if _, err := os.Stat(mine); err != nil {
		t.Fatal("a refused deletion touched the files")
	}
	if rec := do(t, srv.Handler(), "DELETE", "/api/variants/"+id, nil, nil); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(mine); !os.IsNotExist(err) {
		t.Fatalf("files stay: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(kept)); !os.IsNotExist(err) {
		t.Fatalf("kept versions stay: %v", err)
	}
	for _, dir := range []string{other, foreign} {
		if _, err := os.Stat(filepath.Join(dir, "video.mp4")); err != nil {
			t.Fatal("a neighbour video lost its files")
		}
	}
	if rec := do(t, srv.Handler(), "DELETE", "/api/variants/"+id, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("second delete: %d", rec.Code)
	}
	for _, path := range []string{"/api/variants/a%2E%2Eb", "/api/topics/A.B", "/api/sources/x%20y"} {
		if rec := do(t, srv.Handler(), "DELETE", path, nil, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}

func upload(t *testing.T, srv *Server, name string, model color.Model) *httptest.ResponseRecorder {
	t.Helper()
	var file, body bytes.Buffer
	var img image.Image = image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if model == color.RGBAModel {
		opaque := image.NewRGBA(image.Rect(0, 0, 4, 4))
		for i := range opaque.Pix {
			opaque.Pix[i] = 255
		}
		img = opaque
	}
	if err := png.Encode(&file, img); err != nil {
		t.Fatal(err)
	}
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("file", name)
	_, _ = part.Write(file.Bytes())
	_ = form.Close()
	req := httptest.NewRequest("POST", "/api/assets/mascots", &body)
	req.Host = "127.0.0.1:8080"
	req.Header.Set("X-Factory-UI", "1")
	req.Header.Set("Content-Type", form.FormDataContentType())
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestMascotChoiceOfABrand(t *testing.T) {
	srv, store, root := newTestServer(t)
	seedVariantWithVideo(t, store, "video.mp4")
	brands, _ := store.ListBrands(context.Background())
	brand := brands[0].ID
	if err := os.CopyFS(filepath.Join(root, "config", "mascots"), os.DirFS(filepath.Join("..", "..", "config", "mascots"))); err != nil {
		t.Fatal(err)
	}
	var view hostView
	read := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		view = hostView{}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &view) != nil {
			t.Fatalf("%d %s", rec.Code, rec.Body)
		}
	}
	read(do(t, srv.Handler(), "GET", "/api/studio/host?brand="+brand, nil, nil))
	if len(view.Mascots) < 3 || view.Now == nil || view.Settings.Mascot != "auto" {
		t.Fatalf("%+v", view)
	}
	if rec := do(t, srv.Handler(), "GET", view.Now.URL, nil, nil); rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("preview: %d", rec.Code)
	}
	if rec := upload(t, srv, "flat.png", color.RGBAModel); rec.Code != http.StatusBadRequest {
		t.Fatalf("an opaque picture: %d", rec.Code)
	}
	if rec := upload(t, srv, "me.png", color.NRGBAModel); rec.Code != http.StatusCreated {
		t.Fatalf("a transparent picture: %d %s", rec.Code, rec.Body)
	}
	set := view.Settings
	set.Mascot = "file:gone.png"
	put := func() *httptest.ResponseRecorder {
		return do(t, srv.Handler(), "PUT", "/api/studio/host", map[string]any{"brand_id": brand, "settings": set}, nil)
	}
	if rec := put(); rec.Code != http.StatusBadRequest {
		t.Fatalf("a missing picture: %d", rec.Code)
	}
	set.Mascot = "file:me.png"
	read(put())
	if view.Now == nil || view.Now.URL != "/media/asset/mascots/me.png" {
		t.Fatalf("%+v", view.Now)
	}
	set.Mascot = ""
	read(put())
	if view.Now != nil {
		t.Fatal("the host is switched off")
	}
}
