package outbox

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func openPassportTestDB(t *testing.T) (*db.Store, string, string) {
	t.Helper()
	ctx, root := context.Background(), t.TempDir()
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	ts := db.FormatTime(time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC))
	return s, root, ts
}

func execPassportSQL(t *testing.T, s *db.Store, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		if _, err := s.Writer().Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func writeAndReadPassport(t *testing.T, s *db.Store, root, variantID string) (db.VideoPassport, string) {
	t.Helper()
	pkg := filepath.Join(root, "outbox", variantID)
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := WritePassport(context.Background(), s, root, pkg, variantID); err != nil {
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
	return p, string(raw)
}

// The package alone tells where each frame came from, including a clone of another topic's shot
// and a winner-replication clone, with the hash of the file actually used and no leaked secrets.
func TestPassportRestoresShotOrigin(t *testing.T) {
	s, root, ts := openPassportTestDB(t)
	shot := filepath.Join(root, "data", "assets", "topics", "t1", "shots", "a.mp4")
	if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, []byte("frames"), 0o600); err != nil {
		t.Fatal(err)
	}
	execPassportSQL(t, s,
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES
		 ('b1','b1','B1','n','en-US','US','`+ts+`','`+ts+`'),
		 ('b2','b2','B2','n','es-ES','ES','`+ts+`','`+ts+`')`,
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES
		 ('acct1','b1','youtube','@b1','manual_outbox','ACTIVE','`+ts+`','`+ts+`')`,
		`INSERT INTO topics(id,brand_id,query,language,created_at,updated_at) VALUES
		 ('t1','b1','Old town','en-US','`+ts+`','`+ts+`'),
		 ('t2','b1','New town','en-US','`+ts+`','`+ts+`')`,
		`INSERT INTO topic_footage(topic_id,source_url,created_at) VALUES
		 ('t2','https://pexels.example/v/1','2027-01-02T09:00:00.000Z')`,
		`INSERT INTO topic_shots(id,topic_id,source_url,source_title,author,license_terms,file_path,thumb_path,duration_ms,created_at) VALUES
		 ('orig','t1','https://pexels.example/v/1','Street','','','`+filepath.ToSlash(shot)+`','',3000,'2027-01-01T00:00:00.000Z'),
		 ('clone','t2','https://pexels.example/v/1','Street','Ann Lee','Pexels License','`+filepath.ToSlash(shot)+`','',3000,'`+ts+`')`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES
		 ('src_t2','topic://t2','topic','t2','CLIPPED','`+ts+`','`+ts+`')`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES
		 ('c1','src_t2',0,1,'READY','`+ts+`','`+ts+`')`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,render_manifest,qc_status,created_at,updated_at) VALUES
		 ('v1','c1','b1','topic_autopilot','en-US','READY','{"topic_id":"t2"}',
		  '{"script_model":"gemini","voice":"en_US-lessac","tts_engine":"piper","encoder":"h264_amf","cuts":[{"shot_id":"clone","scene":0,"start_ms":0,"end_ms":3000}]}',
		  'PASSED','`+ts+`','`+ts+`'),
		 ('v2','c1','b2','topic_autopilot','es-ES','READY','{"topic_id":"t2"}',
		  '{"script_model":"gemini","voice":"es_ES-davefx","tts_engine":"piper","encoder":"h264_amf","cuts":[{"shot_id":"clone","scene":0,"start_ms":0,"end_ms":3000}]}',
		  'PASSED','`+ts+`','`+ts+`')`,
		`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES
		 ('pub1','v1','acct1','youtube','`+ts+`','PUBLISHED','`+ts+`','`+ts+`')`,
		`INSERT INTO variant_replications(id,source_publication_id,source_variant_id,target_brand_id,target_variant_id,target_language,status,created_at,updated_at) VALUES
		 ('rep1','pub1','v1','b2','v2','es-ES','CREATED','2027-01-03T12:00:00.000Z','2027-01-03T12:00:00.000Z')`,
		`INSERT INTO llm_usage(id,at,model,local,input_tokens,output_tokens,cost_micro,success,variant_id) VALUES
		 (1,'`+ts+`','gemini-flash',0,500,250,4200,1,'v1'),
		 (2,'`+ts+`','gemini-flash',0,900,900,9999,1,NULL)`,
		`INSERT INTO usage_share(usage_id,account_id,amount_micro) VALUES (1,'acct1',4200),(2,'acct1',9999)`,
	)

	p, raw := writeAndReadPassport(t, s, root, "v1")
	if p.TopicQuery != "New town" || p.ScriptModel != "gemini" || p.TTSEngine != "piper" || p.QCStatus != "PASSED" || len(p.Shots) != 1 {
		t.Fatalf("%+v", p)
	}
	if !strings.Contains(p.LLMCost, "4200 micro-USD") {
		t.Fatalf("expected attributed LLM cost, got %q", p.LLMCost)
	}
	if p.ReplicationOrigin != nil {
		t.Fatalf("original variant should not have replication_origin: %+v", p.ReplicationOrigin)
	}
	if strings.Contains(raw, filepath.ToSlash(shot)) || strings.Contains(raw, root) {
		t.Fatalf("passport leaked local filesystem path: %s", raw)
	}
	sh := p.Shots[0]
	if sh.CloneOf != "orig" || sh.SourceURL != "https://pexels.example/v/1" || len(sh.SHA256) != 64 || sh.Missing {
		t.Fatalf("shot origin: %+v", sh)
	}
	if sh.Author != "Ann Lee" || sh.LicenseTerms != "Pexels License" {
		t.Fatalf("shot credit: %+v", sh)
	}
	if sh.CapturedAt != "2027-01-02T09:00:00.000Z" {
		t.Fatalf("expected captured_at from topic_footage, got %q", sh.CapturedAt)
	}

	// Winner-replication clone carries both duplicate file_path shot origin and replication_origin.
	p2, _ := writeAndReadPassport(t, s, root, "v2")
	if p2.ReplicationOrigin == nil {
		t.Fatalf("expected replication_origin on cloned variant")
	}
	ro := p2.ReplicationOrigin
	if ro.SourcePublicationID != "pub1" || ro.SourceBrandID != "b1" || ro.TargetBrandID != "b2" || ro.CreatedAt != "2027-01-03T12:00:00.000Z" {
		t.Fatalf("unexpected replication_origin: %+v", ro)
	}
	if !strings.Contains(p2.LLMCost, "невідома:") {
		t.Fatalf("expected honest unknown LLM cost note for b2 without usage rows, got %q", p2.LLMCost)
	}
	if len(p2.Shots) != 1 || p2.Shots[0].CloneOf != "orig" || len(p2.Shots[0].SHA256) != 64 {
		t.Fatalf("expected cloned shot origin on replicated variant: %+v", p2.Shots)
	}
}

func TestPassportSanitizesSignedURLsAndLoadsFactDetails(t *testing.T) {
	s, root, ts := openPassportTestDB(t)
	execPassportSQL(t, s,
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES
		 ('b1','b1','B1','n','en-US','US','`+ts+`','`+ts+`')`,
		`INSERT INTO topics(id,brand_id,query,language,created_at,updated_at) VALUES
		 ('t1','b1','Space launch','en-US','`+ts+`','`+ts+`')`,
		`INSERT INTO brand_feeds(id,brand_id,provider,target,geo,status,created_at,updated_at) VALUES
		 ('f1','b1','hackernews','','US','ACTIVE','`+ts+`','`+ts+`')`,
		`INSERT INTO feed_items(id,feed_id,brand_id,external_id,title,title_fp,url,topic_id,status,created_at) VALUES
		 ('fi1','f1','b1','ext1','Rocket launch','fp1',
		  'https://user:PASS123@news.example/article?id=7&token=SECRET&X-Amz-Signature=AMZSIG&X-Goog-Credential=GOOG#frag',
		  't1','PROMOTED','`+ts+`')`,
		`INSERT INTO feed_article_facts(feed_item_id,source_url,domain,title,author,published_date,extracted_text,headline_only,extracted_at) VALUES
		 ('fi1','https://news.example/article?id=7&apikey=KEYSECRET&policy=POL&hdnea=HDN',
		  'news.example','Rocket launch','Jane Reporter','2027-01-01','Launch details',0,'`+ts+`')`,
		`INSERT INTO topic_shots(id,topic_id,source_url,source_title,file_path,thumb_path,duration_ms,created_at) VALUES
		 ('s1','t1','https://cdn.example/clip.mp4?token=SECRET&sig=ABC&expires=999','Clip','missing.mp4','',3000,'`+ts+`')`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES
		 ('src_t1','topic://t1','topic','t1','CLIPPED','`+ts+`','`+ts+`')`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES
		 ('c1','src_t1',0,1,'READY','`+ts+`','`+ts+`')`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,script_json,render_manifest,qc_status,created_at,updated_at) VALUES
		 ('v1','c1','b1','topic_autopilot','en-US','READY','{"topic_id":"t1"}',
		  '{"script_model":"gemini","voice":"v","tts_engine":"piper","encoder":"libx264","cuts":[{"shot_id":"s1","scene":0,"start_ms":0,"end_ms":3000}],"audio_assets":[{"kind":"music","sha256":"abc","file_path":"C:/secret/music.mp3"}]}',
		  'PASSED','`+ts+`','`+ts+`')`,
	)

	p, raw := writeAndReadPassport(t, s, root, "v1")
	for _, secret := range []string{"SECRET", "ABC", "PASS123", "AMZSIG", "GOOG", "KEYSECRET", "POL", "HDN", "#frag", "C:/secret/music.mp3", "missing.mp4"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("passport.json leaked %q:\n%s", secret, raw)
		}
	}
	if len(p.Shots) != 1 || p.Shots[0].SourceURL != "https://cdn.example/clip.mp4" || !p.Shots[0].Missing {
		t.Fatalf("unexpected shot sanitization: %+v", p.Shots)
	}
	if len(p.FactSources) != 1 || p.FactSources[0] != "https://news.example/article?id=7" {
		t.Fatalf("unexpected fact_sources: %+v", p.FactSources)
	}
	if len(p.FactDetails) != 1 {
		t.Fatalf("expected 1 fact_detail, got %+v", p.FactDetails)
	}
	fd := p.FactDetails[0]
	if fd.SourceURL != "https://news.example/article?id=7" || fd.Domain != "news.example" ||
		fd.Author != "Jane Reporter" || fd.PublishedDate != "2027-01-01" || fd.HeadlineOnly {
		t.Fatalf("unexpected fact_detail: %+v", fd)
	}
}
