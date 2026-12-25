package db

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"
)

// The full cycle: a ban pauses the channel without moving its content, the replacement swaps the
// proxy, burns the old one so no new account gets it, starts warmup from day 1 and lifts the ban.
func TestBanRecoveryCycleBurnsOldProxy(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,proxy_env_key,created_at,updated_at)
 VALUES('acct_shared','brand_uk','tiktok','@shared','manual_outbox','ACTIVE','camoufox','PROXY_UK_1',?1,?1)`, FormatTime(now))
	res, err := s.MarkChannelBanned(ctx, "acct_uk", "Community strike", now)
	if err != nil || res.Waiting != 1 || res.Passport.State != "banned" || res.Passport.BannedReason != "Community strike" {
		t.Fatal(res, err)
	}
	checkOwner(t, s, "pub_uk", "acct_uk", "SCHEDULED", "")

	bad := BanRecovery{Action: "recover", NewProxyKey: "PROXY_UK_1", BurnOldProxy: true}
	if _, err = s.RecoverChannel(ctx, "acct_uk", bad, now); err == nil || !strings.Contains(err.Error(), "збігається") {
		t.Fatal("the burned key cannot be the replacement", err)
	}
	later := now.Add(time.Hour)
	res, err = s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewProxyKey: "PROXY_UK_2", BurnOldProxy: true,
		NewHandle: "@britain_two", ResetWarmup: true}, later)
	if err != nil {
		t.Fatal(err)
	}
	p := res.Passport
	if res.BurnedProxy != "PROXY_UK_1" || p.ProxyKey != "PROXY_UK_2" || p.Handle != "@britain_two" || p.AccountStatus != "WARMING_UP" ||
		p.BannedAt != nil || p.Mission.Mission != MissionWarmup || p.Mission.Priority != 4 || p.Mission.Overlay != "warmup" ||
		p.SessionStatus != "NEEDS_LOGIN" || res.NeedsReview != 0 {
		t.Fatalf("%+v", res)
	}
	checkOwner(t, s, "pub_uk", "acct_uk", "SCHEDULED", "")
	if st, _ := s.ProxyStatus(ctx, "PROXY_UK_1"); st != ProxyBurned {
		t.Fatal("old proxy must be burned", st)
	}
	proxies, err := s.ListProxies(ctx, []string{"PROXY_UK_3"})
	if err != nil || len(proxies) != 3 || proxies[len(proxies)-1].EnvKey != "PROXY_UK_1" ||
		!strings.Contains(proxies[len(proxies)-1].BurnedReason, "@britain") {
		t.Fatalf("burned keys sort last with their reason: %+v %v", proxies, err)
	}
	if len(proxies[len(proxies)-1].UsedBy) != 1 || proxies[len(proxies)-1].UsedBy[0].ID != "acct_shared" {
		t.Fatalf("the other channel on the burned key stays visible: %+v", proxies[len(proxies)-1].UsedBy)
	}
	if _, err = s.RecoverChannel(ctx, "acct_shared", BanRecovery{Action: "recover", NewProxyKey: "PROXY_UK_1"}, later); err == nil {
		t.Fatal("a burned proxy must not be handed to another account")
	}

	// Graduation from warmup returns the channel to its base mission.
	err = s.WithWriteTx(ctx, func(c *sql.Conn) error { return EndWarmupOverlay(ctx, c, "acct_uk", later) })
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := s.ChannelMission(ctx, "acct_uk"); m.Mission != MissionGrowth || m.Priority != 3 {
		t.Fatal(m)
	}
	events, err := s.ListChannelEvents(ctx, "acct_uk", 10)
	kinds := []string{}
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	if err != nil || strings.Join(kinds, ",") != "mission,recovery,proxy_burned,ban" {
		t.Fatal(kinds, err)
	}
}

// Moving a channel to another brand or region sends what it had queued to manual review: those
// videos were made for the old audience.
func TestRecoveryToAnotherRegionReviewsQueuedVideos(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	res, err := s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewRegion: "de"}, now)
	if err != nil || res.NeedsReview != 1 || res.Passport.Geo != "DE" || res.Passport.State == "banned" {
		t.Fatal(res, err)
	}
	checkOwner(t, s, "pub_uk", "acct_uk", "ACTION_REQUIRED", "Паспорт каналу змінено")
	events, _ := s.ListChannelEvents(ctx, "acct_uk", 5)
	if len(events) != 1 || !strings.HasPrefix(events[0].Message, "Паспорт змінено") {
		t.Fatal("a change without a ban is not logged as a ban", events)
	}
	if _, err = s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewRegion: "JP"}, now); err == nil {
		t.Fatal("planned regions cannot be chosen")
	}
}

func TestRecoveryRefusesBusyChannelAndManualProxy(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	execSeed(t, s, `UPDATE publications SET status='PUBLISHING' WHERE id='pub_uk'`)
	if _, err := s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewHandle: "x"}, now); err == nil {
		t.Fatal("a channel in the middle of a publication cannot change its passport")
	}
	execSeed(t, s, `UPDATE publications SET status='SCHEDULED' WHERE id='pub_uk'`)
	execSeed(t, s, `UPDATE platform_accounts SET publish_mode='manual_outbox', proxy_env_key='' WHERE id='acct_uk'`)
	if _, err := s.RecoverChannel(ctx, "acct_uk", BanRecovery{Action: "recover", NewProxyKey: "PROXY_UK_2"}, now); err == nil {
		t.Fatal("manual delivery does not use a proxy")
	}
}

// The delivery settings of a channel cannot hand out a burned key either; re-saving the key a
// channel already has (to change its visibility) still works.
func TestDeliverySettingsRefuseBurnedProxy(t *testing.T) {
	s, now := missionSetup(t)
	ctx := context.Background()
	execSeed(t, s, `INSERT INTO platform_accounts(id,brand_id,platform,handle,execution_mode,account_status,publish_mode,created_at,updated_at)
 VALUES('acct_new','brand_uk','tiktok','@fresh','manual_outbox','ACTIVE','camoufox',?1,?1)`, FormatTime(now))
	if err := s.SetProxyStatus(ctx, "PROXY_UK_1", ProxyBurned, "test", now); err != nil {
		t.Fatal(err)
	}
	err := s.ConfigurePublisher(ctx, "acct_new", PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_UK_1", Visibility: "private"})
	if err == nil || !strings.Contains(err.Error(), "спалений") {
		t.Fatal("a burned key must not be assigned to another channel", err)
	}
	if err := s.ConfigurePublisher(ctx, "acct_uk", PublisherSettings{Mode: "camoufox", ProxyKey: "PROXY_UK_1", Visibility: "unlisted"}); err != nil {
		t.Fatal("re-saving the current key must work", err)
	}
}
