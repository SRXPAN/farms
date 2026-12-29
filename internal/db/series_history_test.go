package db

import (
	"context"
	"slices"
	"testing"
)

func TestBrandWorksReadsOnlyItsOwnPast(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigratedTestStore(t)
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.Writer().Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	const at = "2026-01-01T00:00:00.000Z"
	run(`INSERT INTO sources(id,url,origin_platform,external_id,status,created_at,updated_at) VALUES('s','https://example.com/v','youtube','v','CLIPPED',?1,?1)`, at)
	for _, b := range []string{"b1", "b2"} {
		run(`INSERT INTO brands(id,name,slug,niche,market_country,language,created_at,updated_at) VALUES(?1,?1,?1,'n','UA','uk-UA',?2,?2)`, b, at)
	}
	add := func(n int, id, brand, status, qc, day string) {
		t.Helper()
		run(`INSERT INTO source_clips(id,source_id,start_ms,end_ms,created_at,updated_at) VALUES('c_'||?1,'s',?2,?2+1,?3,?3)`, id, n, at)
		run(`INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,script_json,status,qc_status,created_at,updated_at) VALUES(?1,'c_'||?1,?2,'r','uk-UA','{"n":'||?3||'}',?4,?5,?6,?6)`,
			id, brand, n, status, qc, "2026-02-"+day+"T00:00:00.000Z")
	}
	add(1, "old", "b1", "READY", "PASSED", "01")
	add(2, "waits", "b1", "REVIEW_BUFFER", "PASSED", "02")
	add(3, "foreign", "b2", "READY", "PASSED", "02")
	add(4, "broken", "b1", "REVIEW_BUFFER", "FAILED", "03")
	add(5, "failed", "b1", "FAILED", "PENDING", "03")
	add(6, "draft", "b1", "MUTATED", "PENDING", "03")
	add(7, "copy", "b1", "READY", "PASSED", "04")
	add(8, "now", "b1", "VALIDATING", "PENDING", "05")
	add(9, "later", "b1", "READY", "PASSED", "06")
	run(`INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,created_at,updated_at) VALUES('a','b1','youtube','@a','manual_outbox',?1,?1)`, at)
	run(`INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,created_at,updated_at) VALUES('p','copy','a','youtube',?1,?1,?1)`, at)
	run(`INSERT INTO variant_replications(id,source_publication_id,source_variant_id,target_brand_id,target_variant_id,target_language,status,created_at,updated_at)
 VALUES('r','p','copy','b1','now','en-US','CREATED',?1,?1),('r2','p','copy','b2',NULL,'en-US','PENDING',?1,?1)`, at)
	for limit, want := range map[int][]string{20: {"waits", "old"}, 1: {"waits"}} {
		got, err := s.BrandWorks(ctx, "now", limit)
		var ids []string
		for _, w := range got {
			ids = append(ids, w.ID)
		}
		if err != nil || !slices.Equal(ids, want) || got[0].Script != `{"n":2}` || got[0].Manifest != "{}" {
			t.Fatalf("%v %v", ids, err)
		}
	}
	if got, err := s.BrandWorks(ctx, "foreign", 20); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}
