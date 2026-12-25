package db

import (
	"context"
	"strings"
	"testing"
	"time"
)

func replacement(t *testing.T, s *Store, now time.Time) string {
	t.Helper()
	a, err := s.CreateAccount(context.Background(), PlatformAccount{ID: "second", BrandID: "brand_uk",
		Platform: "youtube", Handle: "@second", ExecutionMode: "manual_outbox"}, now)
	if err != nil {
		t.Fatal(err)
	}
	return a.ID
}

func checkOwner(t *testing.T, s *Store, pub, owner, state, problem string) {
	t.Helper()
	var got, st, reason, code string
	err := s.Reader().QueryRow(`SELECT account_id,status,coalesce(error_reason,''),coalesce(error_code,'')
	 FROM publications WHERE id=?`, pub).Scan(&got, &st, &reason, &code)
	if err != nil || got != owner || st != state || !strings.Contains(reason, problem) || (problem != "" && code != "NEEDS_HUMAN") {
		t.Fatalf("%s: owner=%q state=%q reason=%q code=%q err=%v", pub, got, st, reason, code, err)
	}
}

func TestBanAccountMovesFreeSlotsAndParksConflicts(t *testing.T) {
	s, now := geoSetup(t)
	id := replacement(t, s, now)
	ts := FormatTime(now)
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
	 VALUES ('occupied','var_uk',?,'youtube',?,'PUBLISHED',?,?)`, id, ts, ts, ts)
	execSeed(t, s, `INSERT INTO source_clips(id,source_id,start_ms,end_ms,recipe_id,status,created_at,updated_at)
	 VALUES ('second_clip','source_uk',32000,62000,'topic_autopilot','READY',?,?)`, ts, ts)
	execSeed(t, s, `INSERT INTO variants(id,clip_id,brand_id,recipe_id,language,status,created_at,updated_at,geo_targets)
	 VALUES('free','second_clip','brand_uk','topic_autopilot','en-GB','READY',?,?, '["acct_uk","second"]')`, ts, ts)
	execSeed(t, s, `INSERT INTO publications(id,variant_id,account_id,platform,scheduled_at,status,created_at,updated_at)
	 VALUES ('free_pub','free','acct_uk','youtube',?,'SCHEDULED',?,?)`, ts, ts, ts)
	st, n, err := s.SetAccountAction(context.Background(), "acct_uk", "ban", now)
	if err != nil || n != 1 || st != "BANNED" {
		t.Fatal(st, n, err)
	}
	var status string
	if err = s.Reader().QueryRow("SELECT account_status FROM platform_accounts WHERE id='acct_uk'").Scan(&status); err != nil || status != "BANNED" {
		t.Fatal(status, err)
	}
	checkOwner(t, s, "pub_uk", "acct_uk", "ACTION_REQUIRED", "вже є")
	checkOwner(t, s, "free_pub", id, "SCHEDULED", "")
	checkOwner(t, s, "occupied", id, "PUBLISHED", "")
}

func TestBanAccountRespectsChannelIntent(t *testing.T) {
	for name, query := range map[string]string{
		"pause":   "UPDATE region_policies SET enabled=0 WHERE region_code='UK'",
		"market":  "UPDATE platform_accounts SET region_code='DE' WHERE id='second'",
		"format":  "UPDATE platform_accounts SET lock_format_sec=70 WHERE id='second'",
		"targets": `UPDATE variants SET geo_targets='["acct_uk"]' WHERE id='var_uk'`,
		"commit":  "UPDATE publications SET commit_point_reached=1 WHERE id='pub_uk'",
	} {
		t.Run(name, func(t *testing.T) {
			s, now := geoSetup(t)
			replacement(t, s, now)
			execSeed(t, s, query)
			st, n, err := s.SetAccountAction(context.Background(), "acct_uk", "ban", now)
			if err != nil || n != 0 || st != "BANNED" {
				t.Fatal(st, n, err)
			}
			checkOwner(t, s, "pub_uk", "acct_uk", "ACTION_REQUIRED", "Перевірте")
		})
	}
}

func TestNewAccountCannotStealGeoLockedSlot(t *testing.T) {
	s, now := geoSetup(t)
	execSeed(t, s, `UPDATE variants SET geo_targets='["acct_uk"]' WHERE id='var_uk'`)
	if _, _, err := s.SetAccountAction(context.Background(), "acct_uk", "ban", now); err != nil {
		t.Fatal(err)
	}
	checkOwner(t, s, "pub_uk", "acct_uk", "SCHEDULED", "")
	replacement(t, s, now)
	checkOwner(t, s, "pub_uk", "acct_uk", "ACTION_REQUIRED", "регіон")
}
