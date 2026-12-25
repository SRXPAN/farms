package allocator

import (
	"context"
	"testing"
	"time"

	"farms/internal/db"
)

// GeoROI retunes only own_product and growth channels without a client campaign. Warmup, a client
// order with its campaign and a banned channel keep their limit and format exactly like a manual
// lock, get no clone slots, and the passport (proxy, region, brand, mission) is never written.
func TestMissionGuardFreezesGeoROI(t *testing.T) {
	for _, tc := range []struct {
		name    string
		setup   func(context.Context, *db.Store, string) error
		guarded bool
	}{
		{"growth", func(context.Context, *db.Store, string) error { return nil }, false},
		{"warmup", func(ctx context.Context, s *db.Store, id string) error {
			_, err := s.SetChannelMission(ctx, id, db.MissionInput{BaseMission: db.MissionWarmup}, epoch)
			return err
		}, true},
		{"client campaign", func(ctx context.Context, s *db.Store, id string) error {
			n := 5
			_, err := s.StartCampaign(ctx, id, db.CampaignInput{ClientName: "Acme", CTAText: "Try Acme", Target: &n}, epoch)
			return err
		}, true},
		{"banned", func(ctx context.Context, s *db.Store, id string) error {
			_, err := s.MarkChannelBanned(ctx, id, "strike", epoch)
			return err
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			svc, a := fixture(t)
			s := svc.Store
			seedRevenue(t, s, a)
			_, err := s.EditRegion(ctx, "US", epoch, func(p *db.RegionPolicy) error {
				p.DefaultShortsFormat = 70
				return nil
			})
			check(t, err)
			_, err = s.Writer().Exec(`UPDATE platform_accounts SET proxy_env_key='PROXY_US_1' WHERE id=?`, a.ID)
			check(t, err)
			check(t, tc.setup(ctx, s, a.ID))
			passport := func() (limit, format int, rest string) {
				t.Helper()
				check(t, s.Reader().QueryRow(`SELECT max_posts_per_day, format_sec, proxy_env_key||'|'||coalesce(region_code,'')||'|'||
 brand_id||'|'||mission||'|'||base_mission||'|'||priority||'|'||base_priority||'|'||account_status FROM platform_accounts WHERE id=?`, a.ID).
					Scan(&limit, &format, &rest))
				return limit, format, rest
			}
			oldLimit, oldFormat, before := passport()
			plan, err := svc.Apply(ctx)
			check(t, err)
			if len(plan.Decisions) != 1 || len(plan.Channels) != 1 || plan.Channels[0].Guarded != tc.guarded {
				t.Fatalf("%+v", plan)
			}
			d := plan.Decisions[0]
			limit, format, after := passport()
			if after != before {
				t.Fatalf("GeoROI wrote the passport: %s -> %s", before, after)
			}
			lanes, err := s.CloneLanes(ctx, epoch.Add(time.Minute))
			check(t, err)
			if !tc.guarded {
				if d.NewLimit != 3 || d.FormatSec != 70 || limit != 3 || format != 70 || d.OverriddenByManual || len(lanes) != 1 {
					t.Fatalf("an unguarded growth channel is retuned: %+v %d %d %v", d, limit, format, lanes)
				}
				return
			}
			if d.NewLimit != oldLimit || d.FormatSec != oldFormat || d.ReplicationSlots != 0 || !d.OverriddenByManual ||
				limit != oldLimit || format != oldFormat {
				t.Fatalf("guarded channel retuned: %+v limit %d format %d", d, limit, format)
			}
			if len(lanes) != 0 {
				t.Fatal("guarded channel offered for clones", lanes)
			}
		})
	}
}
