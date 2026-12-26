package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/toolchain"
)

// The report uses one method, answers quickly, and leaks no folder.
func TestDuplicatesReportEndpoint(t *testing.T) {
	bundled, _ := filepath.Abs(filepath.Join("..", "..", "tools", "ffmpeg"))
	t.Setenv("PATH", bundled+string(os.PathListSeparator)+os.Getenv("PATH"))
	srv, store, root := newTestServer(t)
	ff, _, err := toolchain.Resolve(root).LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg required")
	}
	a, b := filepath.Join(root, "temp", "a.mp4"), filepath.Join(root, "temp", "b.mp4")
	if err := os.MkdirAll(filepath.Dir(a), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"-f", "lavfi", "-i", "mandelbrot=s=320x180:r=15", "-t", "3", "-pix_fmt", "yuv420p", a},
		{"-i", a, "-vf", "scale=256:144", "-crf", "30", b},
	} {
		if out, err := exec.Command(ff, append([]string{"-nostdin", "-loglevel", "error"}, args...)...).CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	ts := "2026-12-26T00:00:00.000Z"
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B','n','en-US','US','` + ts + `','` + ts + `')`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('s1','https://e.test/1','youtube','e1','CLIPPED','` + ts + `','` + ts + `')`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('c1','s1',0,1,'READY','` + ts + `','` + ts + `'),('c2','s1',1,2,'READY','` + ts + `','` + ts + `'),('c3','s1',2,3,'READY','` + ts + `','` + ts + `')`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,video_path,duration_sec,created_at,updated_at) VALUES
		 ('v1','c1','b1','r','en-US','READY','temp/a.mp4',3,'` + ts + `','` + ts + `'),
		 ('v2','c2','b1','r','en-US','READY','temp/b.mp4',NULL,'` + ts + `','` + ts + `'),
		 ('v3','c3','b1','r','en-US','READY','temp/gone.mp4',3,'` + ts + `','` + ts + `')`,
	} {
		if _, err := store.Writer().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	var res struct {
		Running bool   `json:"running"`
		Checked int    `json:"total_checked"`
		Skipped int    `json:"skipped"`
		Method  string `json:"method"`
		Groups  []struct {
			A, B struct{ ID, Path string }
		} `json:"groups"`
	}
	for range 10 {
		start := time.Now()
		req := httptest.NewRequest(http.MethodGet, "/api/media/duplicates-report", nil)
		req.Host = "127.0.0.1:8080"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || time.Since(start) > dupesWait+4*time.Second || strings.Contains(rec.Body.String(), filepath.Base(root)) {
			t.Fatal(rec.Code, time.Since(start), rec.Body.String())
		}
		res.Groups = nil
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if !res.Running {
			break
		}
	}
	if res.Running || res.Checked != 2 || res.Skipped != 1 || res.Method == "" || len(res.Groups) != 1 ||
		res.Groups[0].A.ID != "v1" || res.Groups[0].B.ID != "v2" || res.Groups[0].A.Path != "a.mp4" {
		t.Fatalf("%+v", res)
	}
}
