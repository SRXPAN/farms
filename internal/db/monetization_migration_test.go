package db_test

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"farms/internal/backup"
	"farms/internal/db"
	"farms/internal/monetize"
	"farms/migrations"
)

// A backup made before Phase 6A is upgraded without losing settings or the meaning of old videos.
func TestUpgradeMonetizationSnapshot(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	old := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "0006" {
			continue
		}
		raw, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		old[name] = &fstest.MapFile{Data: raw}
	}
	s, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.MigrateFS(ctx, old); err != nil {
		t.Fatal(err)
	}
	const ts = "2026-12-01T10:00:00.000Z"
	for _, q := range []string{
		`INSERT INTO brands(id,slug,name,niche,language,market_country,target_timezone,cta_text,offer_url,auto_approve,created_at,updated_at) VALUES
 ('b_shop','shop','Shop','n','en-US','US','UTC','Link in bio','https://example.com/a?x=1',1,?1,?1),
 ('b_plain','plain','Plain','n','en-US','US','UTC','','',0,?1,?1)`,
		`INSERT INTO topics(id,brand_id,query,language,status,created_at,updated_at) VALUES('t1','b_shop','GTA 6','en-US','READY',?1,?1),('t2','b_plain','Empty','en-US','NEW',?1,?1)`,
		`INSERT INTO topic_shots(id,topic_id,source_url,file_path,thumb_path,duration_ms,is_clean,created_at) VALUES
 ('s1','t1','https://youtu.be/a','a1.mp4','a1.jpg',3000,1,?1),('s2','t1','https://youtu.be/a','a2.mp4','a2.jpg',3000,0,?1),('s3','t1','https://youtu.be/b','b1.mp4','b1.jpg',3000,1,?1)`,
		`INSERT INTO sources(id,origin_platform,external_id,url,status,created_at,updated_at) VALUES('src_t1','topic','t1','topic:t1','CLIPPED',?1,?1)`,
		`INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES
 ('c1','src_t1',0,999,'topic_autopilot','READY',?1,?1),('c2','src_t1',1000,1999,'topic_autopilot','READY',?1,?1)`,
		`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES
 ('v_shop','c1','b_shop','topic_autopilot','en-US','READY',?1,?1),('v_new','c2','b_shop','long_talking_basic','en-US','PENDING',?1,?1),
 ('v_plain','c1','b_plain','topic_autopilot','en-US','REVIEW_BUFFER',?1,?1)`,
	} {
		if _, err = s.Writer().Exec(q, ts); err != nil {
			t.Fatal(err)
		}
	}
	a, err := s.CreateAccount(ctx, db.PlatformAccount{BrandID: "b_shop", Platform: "youtube", Handle: "@shop"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Writer().Exec(`INSERT INTO publications(id,variant_id,account_id,platform,status,scheduled_at,published_at,created_at,updated_at,studio_visibility,metrics_checked_at)
 VALUES('pub_one','v_shop',?1,'youtube','PUBLISHED',?2,?2,?2,?2,'private',?2)`, a.ID, ts); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Writer().Exec(`INSERT INTO publication_metrics(publication_id,views,clicks,collected_at) VALUES('pub_one',100,3,?)`, ts); err != nil {
		t.Fatal(err)
	}
	path, err := backup.Create(ctx, s, root, 14)
	if err != nil {
		t.Fatal(err)
	}
	up, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer up.Close()
	for range 2 {
		if err = up.MigrateFS(ctx, migrations.FS); err != nil {
			t.Fatal(err)
		}
	}

	policies, err := up.BrandPolicies(ctx)
	if err != nil || len(policies) != 2 {
		t.Fatal(policies, err)
	}
	defaults := monetize.Policy{Preset: monetize.Short40, CTA: monetize.CTARatio, Approve: monetize.ApproveManual}
	if policies["b_plain"].Policy != defaults || policies["b_shop"].Approve != monetize.ApproveQC || policies["b_shop"].Slot != 0 {
		t.Fatal("auto_approve was not carried over", policies)
	}
	for id, want := range map[string]struct {
		applied bool
		url     string
	}{"v_shop": {true, "https://example.com/a?x=1"}, "v_new": {}, "v_plain": {}} {
		v, err := up.GetVariantView(ctx, id)
		if err != nil || v.CTAApplied != want.applied || v.OfferURL != want.url || v.QCStatus != db.QCPending || v.DurationPreset != monetize.Short40 {
			t.Fatalf("%s: %+v %v", id, v, err)
		}
	}
	known, err := up.KnownFootage(ctx, "t1")
	if err != nil || len(known) != 2 {
		t.Fatal(known, err)
	}
	topic, err := up.GetTopic(ctx, "t1")
	if err != nil || topic.ScoutRound != 1 || topic.Policy != (monetize.Policy{}) {
		t.Fatalf("%+v %v", topic, err)
	}
	var preserved int
	if err = up.Reader().QueryRow(`SELECT count(*) FROM publication_metrics m JOIN publications p ON p.id=m.publication_id
 WHERE p.studio_visibility='private' AND p.metrics_checked_at=? AND m.clicks=3 AND m.views=100`, ts).Scan(&preserved); err != nil || preserved != 1 {
		t.Fatal("history lost", err)
	}
	var broken int
	if err = up.Reader().QueryRow("SELECT count(*) FROM pragma_foreign_key_check").Scan(&broken); err != nil || broken != 0 {
		t.Fatal(broken, err)
	}
	// `factory brand add --auto-approve` writes only the original flag.
	b, err := up.CreateBrand(ctx, db.Brand{Name: "N", Slug: "new", MarketCountry: "US", TargetTimezone: "UTC", Language: "en-US", Niche: "n", AutoApprove: true}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if p, err := up.PolicyFor(ctx, b.ID, ""); err != nil || p.Approve != monetize.ApproveQC {
		t.Fatal(p, err)
	}
}
