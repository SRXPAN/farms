package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"farms/internal/db"
)

func fileSHA(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func available(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

func soakTopic(t *testing.T, store *db.Store, brandID string) db.Topic {
	t.Helper()
	topics, err := store.ListTopics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tp := range topics {
		if tp.BrandID == brandID {
			return tp
		}
	}
	t.Fatal("the feed item did not become a topic")
	return db.Topic{}
}

func soakVariant(t *testing.T, store *db.Store, topicID string) db.VariantView {
	t.Helper()
	angles, err := store.ListTopicAngles(context.Background(), topicID)
	if err != nil || len(angles) == 0 {
		t.Fatal("no video of the topic", err)
	}
	v, err := store.GetVariantView(context.Background(), angles[len(angles)-1].VariantID)
	if len(angles) > 1 { // the held draft of the semantic check is newer
		v, err = store.GetVariantView(context.Background(), angles[0].VariantID)
	}
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// checkSoakRepair wants a video that failed on loudness and a frozen shot and passed after a remix with
// a spare shot.
func checkSoakRepair(t *testing.T, v db.VariantView) {
	t.Helper()
	var m struct {
		Repairs []db.QCRepair `json:"qc_repairs"`
	}
	if err := json.Unmarshal([]byte(v.RenderManifest), &m); err != nil {
		t.Fatal(err)
	}
	if v.QCStatus != db.QCPassed || v.VideoPath == nil || len(m.Repairs) == 0 || m.Repairs[0].TargetLUFS == nil ||
		m.Repairs[0].Revoice || len(m.Repairs[0].Rejected) == 0 {
		t.Fatalf("QC %s, repairs %+v, status %s %s, report %s", v.QCStatus, m.Repairs, v.Status, v.ErrorReason, v.QCReport)
	}
	t.Logf("       QC passed after %d repair(s), banned %v, mix target %.1f LUFS", len(m.Repairs), m.Repairs[0].Rejected, *m.Repairs[0].TargetLUFS)
}

// checkSoakOutbox wants one clean package per channel: white-listed files, a passport, no local paths.
func checkSoakOutbox(t *testing.T, store *db.Store, root, variant string) {
	t.Helper()
	packages, err := filepath.Glob(filepath.Join(root, "outbox", "*", "*", "*", "passport.json"))
	if err != nil || len(packages) == 0 {
		t.Fatal("no Outbox passport", err)
	}
	allowed := " video.mp4 caption.txt meta.json passport.json cover.jpg subs.srt subs.vtt "
	for _, file := range packages {
		entries, err := os.ReadDir(filepath.Dir(file))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if !strings.Contains(allowed, " "+e.Name()+" ") {
				t.Fatalf("%s is not allowed in Outbox", e.Name())
			}
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var p db.VideoPassport
		decodeBody(t, raw, &p)
		if p.VariantID != variant || p.TTSEngine == "" || p.Encoder != "libx264" || len(p.Shots) < 8 || p.QCStatus != db.QCPassed ||
			p.LLMUsage.Calls != 1 || p.Shots[0].Author != "Orbit Archive" || len(p.FactDetails) != 1 || p.FactDetails[0].Author != "Jane Roe" || p.FactDetails[0].HeadlineOnly {
			t.Fatalf("passport: %s", raw)
		}
		if strings.Contains(string(raw), filepath.Base(filepath.Dir(root))) || strings.Contains(string(raw), `:\\`) || strings.Contains(string(raw), soakSecret) {
			t.Fatalf("the passport leaks local data: %s", raw)
		}
	}
	t.Logf("       %d Outbox packages", len(packages))
}

// checkSoakGuard: healthy P1..P4 channels of the brand pass, a foreign language, a foreign channel and
// a banned channel never do.
func checkSoakGuard(t *testing.T, store *db.Store, accounts map[string]string) {
	t.Helper()
	ctx := context.Background()
	pubs := map[string]string{} // channel -> publication
	rows, err := store.Reader().Query(`SELECT account_id, id FROM publications`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var acc, id string
		if err := rows.Scan(&acc, &id); err != nil {
			t.Fatal(err)
		}
		pubs[acc] = id
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	for mission, acc := range accounts {
		id := pubs[acc]
		if id == "" {
			t.Fatalf("channel %s has no publication, have %v", mission, pubs)
		}
		if v, err := store.PublicationGuard(ctx, id, time.Now(), false); err != nil || !v.Allow {
			t.Fatalf("%s must pass: %+v %v", mission, v, err)
		}
	}
	verdict := func(name, change, restore string, hold bool, id string) {
		t.Helper()
		if _, err := store.Writer().Exec(change); err != nil {
			t.Fatal(name, err)
		}
		v, err := store.PublicationGuard(ctx, id, time.Now(), false)
		if err != nil || v.Allow || v.Hold != hold {
			t.Fatalf("%s: %+v %v", name, v, err)
		}
		if _, err := store.Writer().Exec(restore); err != nil {
			t.Fatal(name, err)
		}
	}
	id, acc := pubs[accounts["growth"]], accounts["growth"]
	verdict("foreign language", `UPDATE variants SET language='de-DE'`, `UPDATE variants SET language='en-US'`, false, id)
	verdict("channel outside the targets", `UPDATE variants SET geo_targets='["acc_other"]'`, `UPDATE variants SET geo_targets=NULL`, false, id)
	verdict("banned channel", `UPDATE platform_accounts SET account_status='BANNED' WHERE id='`+acc+`'`,
		`UPDATE platform_accounts SET account_status='ACTIVE' WHERE id='`+acc+`'`, true, id)
}

// checkSoakLeaks: the key never reaches the database, the log or the UI, and nothing is left half-written.
func checkSoakLeaks(t *testing.T, store *db.Store, root string) {
	t.Helper()
	if _, err := store.Writer().Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"data", "logs", "outbox", "temp"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.HasSuffix(p, ".part") {
				t.Errorf("half-written file %s", p)
			}
			if ext := filepath.Ext(p); ext == ".mp4" || ext == ".wav" || ext == ".jpg" {
				return nil
			}
			if data, err := os.ReadFile(p); err == nil && strings.Contains(string(data), soakSecret) {
				t.Errorf("the LLM key leaked to %s", p)
			}
			return nil
		})
	}
	var check string
	if err := store.Reader().QueryRow(`PRAGMA quick_check`).Scan(&check); err != nil || check != "ok" {
		t.Fatal(check, err)
	}
}
