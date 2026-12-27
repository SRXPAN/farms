package outbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/rights"
)

// The package tells what was known about every shot and why it stands in its scene. A withdrawn permission
// leaves no package at all.
func TestPassportAndExportKnowTheRights(t *testing.T) {
	ctx := context.Background()
	s, root, ts := openPassportTestDB(t)
	now := time.Date(2027, 1, 2, 11, 0, 0, 0, time.UTC)
	if err := os.MkdirAll(filepath.Join(root, "temp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "temp", "video.mp4"), []byte("video"), 0o600); err != nil {
		t.Fatal(err)
	}
	execPassportSQL(t, s,
		`INSERT INTO brands(id,slug,name,niche,language,market_country,created_at,updated_at) VALUES('b1','b1','B1','n','en-US','US','`+ts+`','`+ts+`')`,
		`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,created_at,updated_at) VALUES
		 ('a1','b1','youtube','@b1','manual_outbox','ACTIVE','`+ts+`','`+ts+`')`,
		`INSERT INTO topics(id,brand_id,query,language,created_at,updated_at) VALUES('t1','b1','Titanic','en-US','`+ts+`','`+ts+`')`,
		`INSERT INTO topic_shots(id,topic_id,source_url,source_title,author,license_terms,file_path,thumb_path,duration_ms,created_at,sha256,taken_at) VALUES
		 ('s1','t1','https://commons.wikimedia.org/wiki/File:Titanic.webm','Titanic','White Star','Public domain','gone1.mp4','',3000,'`+ts+`','aa11','1911-05-31'),
		 ('s2','t1','https://youtu.be/tour1234567','Tour','','','gone2.mp4','',3000,'`+ts+`','bb22','')`,
		`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('src_t1','topic://t1','topic','t1','CLIPPED','`+ts+`','`+ts+`')`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,status,created_at,updated_at) VALUES('c1','src_t1',0,1,'READY','`+ts+`','`+ts+`')`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,video_path,script_json,render_manifest,qc_status,created_at,updated_at) VALUES
		 ('v1','c1','b1','topic_autopilot','en-US','READY','`+filepath.ToSlash(filepath.Join(root, "temp", "video.mp4"))+`',
		 '{"topic_id":"t1","shot_ids":["s1"],"scenes":[{"need":{"kind":"archive"},"pick":{"shot":"s1","by":"picture","state":"ok","label":"archive","year":"1911","reason":"показує те саме","spare":["s2"]}}]}',
		 '{"cuts":[{"shot_id":"s1","scene":1,"start_ms":0,"end_ms":3000},{"shot_id":"s2","scene":1,"start_ms":0,"end_ms":2000}]}','PASSED','`+ts+`','`+ts+`')`,
		`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at) VALUES('p1','v1','a1','youtube','`+ts+`','SCHEDULED','`+ts+`','`+ts+`')`)
	if err := s.SetFootageGrant(ctx, "s2", &rights.Grant{Kind: rights.Contract, Proof: "private letter №7", Platforms: []string{"youtube"}, Attribution: true}, now); err != nil {
		t.Fatal(err)
	}
	p, raw := writeAndReadPassport(t, s, root, "v1")
	first, second := p.Shots[0], p.Shots[1]
	if first.TakenAt != "1911-05-31" || first.SHA256 != "aa11" || first.RightsKind != rights.Public || !first.Derivatives || first.Role != "archive" ||
		first.ChosenBy != "picture" || first.Label != "archive" || first.Reason != "показує те саме" {
		t.Fatalf("%+v", first)
	}
	if second.RightsKind != rights.Contract || !second.Attribution || len(second.Platforms) != 1 || !strings.Contains(second.Reason, "продовження") {
		t.Fatalf("%+v", second)
	}
	if strings.Contains(raw, "private letter") || strings.Contains(raw, "gone1") {
		t.Fatal("the passport leaked the proof or a path")
	}

	clock := func() time.Time { return now }
	if err := s.SetFootageGrant(ctx, "s2", &rights.Grant{Kind: rights.Denied}, now); err != nil {
		t.Fatal(err)
	}
	res, err := ExportDue(ctx, s, root, true, clock, nil)
	if err != nil || res.Exported != 0 || res.Failed != 1 || !strings.Contains(res.Errors[0], "відкликано") {
		t.Fatalf("%+v %v", res, err)
	}
	if err := s.SetFootageGrant(ctx, "s2", &rights.Grant{Kind: rights.Own}, now); err != nil {
		t.Fatal(err)
	}
	if res, err = ExportDue(ctx, s, root, false, clock, nil); err != nil || res.Exported != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	var status string
	if err := s.Reader().QueryRow("SELECT status FROM publications WHERE id='p1'").Scan(&status); err != nil || status != "EXPORTED" {
		t.Fatal(status, err)
	}
}
