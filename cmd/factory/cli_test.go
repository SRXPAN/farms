package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestCLIBrandAccountStatusAndRetry(t *testing.T) {
	root := t.TempDir()
	var out, errBuf bytes.Buffer
	log := testLogger()

	// 1. Add brand via CLI
	if code := run([]string{
		"brand", "add",
		"--root", root,
		"--slug", "tech_us",
		"--name", "Tech US",
		"--niche", "tech",
		"--lang", "en-US",
		"--country", "US",
		"--tz", "America/New_York",
	}, &out, &errBuf, log); code != 0 {
		t.Fatalf("brand add failed (%d): %s", code, errBuf.String())
	}

	// 2. List brands as JSON
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"brand", "list", "--root", root, "--json"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("brand list failed (%d): %s", code, errBuf.String())
	}
	var brands []db.Brand
	if err := json.Unmarshal(out.Bytes(), &brands); err != nil || len(brands) != 1 || brands[0].ID != "brand_tech_us" {
		t.Fatalf("unexpected brand list JSON: %s (err=%v)", out.String(), err)
	}

	// 3. Add, pause, resume, ban account via CLI
	out.Reset()
	errBuf.Reset()
	if code := run([]string{
		"account", "add",
		"--root", root,
		"--id", "acc_yt_1",
		"--brand", "brand_tech_us",
		"--platform", "youtube",
		"--handle", "@techus1",
	}, &out, &errBuf, log); code != 0 {
		t.Fatalf("account add failed (%d): %s", code, errBuf.String())
	}

	for _, action := range []string{"pause", "resume", "ban"} {
		out.Reset()
		errBuf.Reset()
		if code := run([]string{"account", action, "--root", root, "acc_yt_1"}, &out, &errBuf, log); code != 0 {
			t.Fatalf("account %s failed (%d): %s", action, code, errBuf.String())
		}
	}

	// Replacement account after ban should succeed.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{
		"account", "add",
		"--root", root,
		"--id", "acc_yt_2",
		"--brand", "brand_tech_us",
		"--platform", "youtube",
		"--handle", "@techus2",
	}, &out, &errBuf, log); code != 0 {
		t.Fatalf("replacement account add failed (%d): %s", code, errBuf.String())
	}

	// 4. Seed a FAILED source & NEEDS_HUMAN commit_point=1 publication to test status + retry CLI.
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_ = store.MigrateFS(ctx, migrations.FS)
	ts := db.FormatTime(time.Now())
	_, _ = store.Writer().ExecContext(ctx,
		"INSERT INTO sources(id,url,origin_platform,external_id,status,error_code,error_reason,created_at,updated_at) VALUES('src_fail','https://yt/f','youtube','f1','FAILED','TRANSIENT_ERROR','net drop',?,?)",
		ts, ts,
	)
	_, _ = store.Writer().ExecContext(ctx,
		"INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at) VALUES('clip_1','src_fail',0,15000,'long_talking_basic','READY',?,?)",
		ts, ts,
	)
	_, _ = store.Writer().ExecContext(ctx,
		"INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at) VALUES('var_1','clip_1','brand_tech_us','long_talking_basic','en-US','READY',?,?)",
		ts, ts,
	)
	_, _ = store.Writer().ExecContext(ctx,
		"INSERT INTO publications(id,variant_id,account_id,platform,commit_point_reached,scheduled_at,status,error_code,created_at,updated_at) VALUES('pub_1','var_1','acc_yt_2','youtube',1,?,'NEEDS_HUMAN','VERIFY_IF_PUBLISHED',?,?)",
		ts, ts, ts,
	)
	_ = store.Close()

	// Status JSON
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"status", "--root", root, "--json"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("status --json failed (%d): %s", code, errBuf.String())
	}
	var rep db.StatusReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal status JSON: %v", err)
	}
	if rep.Counts["sources"]["FAILED"] != 1 || len(rep.Problems) != 2 {
		t.Fatalf("unexpected status report: %+v", rep)
	}

	// Retry source succeeds
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"retry", "--root", root, "source", "src_fail"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("retry source failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "PENDING") {
		t.Errorf("expected PENDING in retry output: %s", out.String())
	}

	// Retry publication without --force-reupload fails, with --force-reupload succeeds
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"retry", "--root", root, "publication", "pub_1"}, &out, &errBuf, log); code == 0 {
		t.Fatalf("expected retry publication without --force-reupload to fail")
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"retry", "--root", root, "--force-reupload", "publication", "pub_1"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("retry publication with --force-reupload failed (%d): %s", code, errBuf.String())
	}
}
