package outbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

// The package alone tells where each frame came from, including a clone of another topic's shot,
// with the hash of the file actually used.
func TestPassportRestoresShotOrigin(t *testing.T) {
	ctx, root := context.Background(), t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	ts := db.FormatTime(now)
	shot := filepath.Join(root, "data", "assets", "topics", "t1", "shots", "a.mp4")
	if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, []byte("frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B','n','en-US','US','` + ts + `','` + ts + `')`,
		`INSERT INTO topics(id,brand_id,query,language,created_at,updated_at) VALUES('t1','b1','Old town','en-US','` + ts + `','` + ts + `'),('t2','b1','New town','en-US','` + ts + `','` + ts + `')`,
		`INSERT INTO topic_shots(id,topic_id,source_url,source_title,file_path,thumb_path,duration_ms,created_at) VALUES
		 ('orig','t1','https://pexels.example/v/1','Street','` + filepath.ToSlash(shot) + `','',3000,'2027-01-01T00:00:00.000Z'),
		 ('clone','t2','https://pexels.example/v/1','Street','` + filepath.ToSlash(shot) + `','',3000,'` + ts + `')`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src_t2','topic://t2','topic','t2','CLIPPED','` + ts + `','` + ts + `')`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('c1','src_t2',0,1,'READY','` + ts + `','` + ts + `')`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,render_manifest,qc_status,created_at,updated_at)
		 VALUES('v1','c1','b1','topic_autopilot','en-US','READY','{"topic_id":"t2"}',
		 '{"script_model":"gemini","voice":"en_US-lessac","tts_engine":"piper","encoder":"h264_amf","cuts":[{"shot_id":"clone","scene":0,"start_ms":0,"end_ms":3000}]}',
		 'PASSED','` + ts + `','` + ts + `')`,
	} {
		if _, err := s.Writer().Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	pkg := filepath.Join(root, "outbox", "pkg")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WritePassport(ctx, s, root, pkg, "v1"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(pkg, "passport.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p db.VideoPassport
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if p.TopicQuery != "New town" || p.ScriptModel != "gemini" || p.TTSEngine != "piper" || p.QCStatus != "PASSED" || len(p.Shots) != 1 {
		t.Fatalf("%+v", p)
	}
	sh := p.Shots[0]
	if sh.CloneOf != "orig" || sh.SourceURL != "https://pexels.example/v/1" || len(sh.SHA256) != 64 || sh.Missing {
		t.Fatalf("shot origin: %+v", sh)
	}
}
