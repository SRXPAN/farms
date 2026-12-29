package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
	"farms/migrations"
)

func TestCLIOutboxConfirmApproveAndRunDryRun(t *testing.T) {
	root := t.TempDir()
	ctx := context.Background()
	now := time.Date(2026, 12, 9, 14, 0, 0, 0, time.UTC)

	// Copy config/recipes, config/blacklist, config/sanity for `factory run --dry-run`.
	for _, rel := range []string{"config"} {
		src := filepath.Join("..", "..", rel)
		dst := filepath.Join(root, rel)
		_ = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			r, _ := filepath.Rel(src, p)
			target := filepath.Join(dst, r)
			_ = os.MkdirAll(filepath.Dir(target), 0o755)
			data, _ := os.ReadFile(p)
			return os.WriteFile(target, data, 0o644)
		})
	}
	envContent := "HARDWARE_DEVICE=cpu\nLLM_PROVIDER=ollama\nLLM_BASE_URL=http://localhost:11434/v1\nLLM_MODEL=qwen2.5:7b\nDISK_MIN_FREE_GB=15\nJITTER_MIN_MINUTES=-15\nJITTER_MAX_MINUTES=25\nHTTP_ADDR=127.0.0.1:8080\n"
	_ = os.WriteFile(filepath.Join(root, ".env"), []byte(envContent), 0o600)

	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}

	b, _ := store.CreateBrand(ctx, db.Brand{
		ID: "brand_uk", Slug: "uk", Name: "UK Tech", Niche: "tech",
		Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "Europe/Kyiv", CTAText: "Лінк у біо",
	}, now)
	acc, _ := store.CreateAccount(ctx, db.PlatformAccount{
		ID: "acc_uk_yt", BrandID: b.ID, Platform: "youtube", Handle: "@uktech",
		ExecutionMode: "manual_outbox", CTAMode: "bio_link",
	}, now)
	src, _, _ := store.AddOrGetSource(ctx, "https://youtu.be/dQw4w9WgXcQ", now)
	clip, _, _ := store.CreateOrGetClip(ctx, db.SourceClip{SourceID: src.ID, StartMs: 0, EndMs: 25000, RecipeID: "long_talking_basic"}, now)
	_, _ = store.ClaimJob(ctx, db.TableSourceClips, clip.ID, "PENDING", "CUTTING", "b1", now)
	_ = store.UpdateClipReady(ctx, clip.ID, "c.mp4", "t.json", now)

	v, _, _ := store.CreateOrGetVariant(ctx, db.Variant{ClipID: clip.ID, BrandID: b.ID, RecipeID: "long_talking_basic", Language: "uk-UA"}, now)
	_, _ = store.ClaimJob(ctx, db.TableVariants, v.ID, "PENDING", "MUTATING", "b1", now)
	_ = store.SaveVariantMutation(ctx, v.ID, "hook", `{"caption_text":"Тест"}`, db.VideoCTA{}, now)
	_, _ = store.ClaimJob(ctx, db.TableVariants, v.ID, "MUTATED", "RENDERING", "b1", now)
	vidFile := filepath.Join(root, "temp", "vid.mp4")
	_ = os.MkdirAll(filepath.Dir(vidFile), 0o755)
	_ = os.WriteFile(vidFile, []byte("mp4-bytes"), 0o644)
	_ = store.SaveVariantRender(ctx, v.ID, vidFile, "", 25.0, now)
	_, _ = store.ClaimJob(ctx, db.TableVariants, v.ID, "RENDERED", "VALIDATING", "b1", now)
	_, _ = store.CompleteVariantQC(ctx, v.ID, db.QCPassed, false, "{}", 25, now) // REVIEW_BUFFER
	script, evidence, _ := store.VideoTexts(ctx, v.ID)
	if err := store.WithWriteTx(ctx, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO video_decisions(variant_id,video_sha256,script_sha256,evidence_sha256,rules,state,score,checked,report,approval,created_at)
VALUES(?,?,?,?,'r','ready',91,100,'{}','',?)`, v.ID, db.TextHash("mp4-bytes"), script, evidence, db.FormatTime(now))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	seen, err := store.VideoDecision(ctx, v.ID)
	if err != nil || seen == nil {
		t.Fatal(seen, err)
	}
	_ = store.Close()

	var out, errBuf bytes.Buffer
	log := testLogger()

	// 1. Approve variant via CLI. The command names the check, and only that check is approved.
	check := strconv.FormatInt(seen.ID, 10)
	if code := run([]string{"approve", "--root", root, v.ID}, &out, &errBuf, log); code == 0 || !strings.Contains(errBuf.String(), "--check "+check) {
		t.Fatalf("approved without a check (%d): %s", code, errBuf.String())
	}
	if code := run([]string{"approve", "--root", root, "--check", "999", v.ID}, &out, &errBuf, log); code == 0 {
		t.Fatal("approved with a foreign check")
	}
	errBuf.Reset()
	if code := run([]string{"approve", "--root", root, "--check", check, v.ID}, &out, &errBuf, log); code != 0 {
		t.Fatalf("approve failed (%d): %s", code, errBuf.String())
	}

	// Re-open briefly to insert a SCHEDULED publication to test outbox + confirm
	store, _ = db.Open(filepath.Join(root, "data", "factory.db"))
	pub, _, _ := store.CreateOrGetPublication(ctx, db.Publication{
		ID: "pub_cli_1", VariantID: v.ID, AccountID: acc.ID, Platform: "youtube",
		CaptionText: "Опис відео", ScheduledAt: db.FormatTime(now.Add(time.Hour)),
	}, now)
	_ = store.Close()

	// 2. factory run --dry-run
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"run", "--root", root, "--dry-run", "--json"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("run --dry-run failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"dry_run": true`) {
		t.Fatalf("expected dry_run JSON output, got %s", out.String())
	}

	// 3. factory outbox exports SCHEDULED -> EXPORTED
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"outbox", "--root", root, "--json"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("outbox failed (%d): %s", code, errBuf.String())
	}
	var rows []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Dir    string `json:"dir"`
	}
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil || len(rows) != 1 || rows[0].Status != "EXPORTED" {
		t.Fatalf("unexpected outbox JSON: %s (err=%v)", out.String(), err)
	}
	if _, err := os.Stat(filepath.Join(rows[0].Dir, "meta.json")); err != nil {
		t.Fatalf("expected outbox meta.json on disk: %v", err)
	}

	// 4. factory publish confirm <pub_id> --url ...
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"publish", "confirm", "--root", root, pub.ID, "--url", "https://youtube.com/shorts/abc12345678", "--visibility", "public"}, &out, &errBuf, log); code != 0 {
		t.Fatalf("publish confirm failed (%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "PUBLISHED") {
		t.Errorf("expected PUBLISHED confirmation, got: %s", out.String())
	}
}
