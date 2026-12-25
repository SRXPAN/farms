package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"farms/internal/regions"
)

type ProvisionCheck struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type Onboarding struct {
	ID        string           `json:"id"`
	Stage     string           `json:"onboarding_stage"`
	Region    string           `json:"region"`
	Managed   bool             `json:"managed"`
	Report    []ProvisionCheck `json:"report"`
	Done      int              `json:"warmup_days_done"`
	Target    int              `json:"warmup_target_days"`
	Last      string           `json:"last_warmup_at"`
	Confirmed bool             `json:"manual_login_confirmed"`
	Profile   string           `json:"cloned_profile_from"`
}

func (s *Store) Onboarding(ctx context.Context, id string) (Onboarding, error) {
	var o Onboarding
	var raw string
	err := s.reader.QueryRowContext(ctx, `SELECT id,onboarding_stage,geo_tag,onboarding_managed,provision_report_json,
 warmup_days_done,warmup_target_days,coalesce(last_warmup_at,''),manual_login_confirmed,cloned_profile_from
 FROM android_devices WHERE id=?`, id).Scan(&o.ID, &o.Stage, &o.Region, &o.Managed, &raw, &o.Done, &o.Target, &o.Last, &o.Confirmed, &o.Profile)
	if err != nil {
		return o, err
	}
	return o, json.Unmarshal([]byte(raw), &o.Report)
}

func (s *Store) changeOnboarding(ctx context.Context, query string, args ...any) error {
	return s.WithWriteTx(ctx, func(c *sql.Conn) error {
		res, err := c.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("дія недоступна на цьому кроці або ресурс зайнятий")
		}
		return nil
	})
}

// BeginProvision reserves the port while the caller owns the phone's BUSY claim.
func (s *Store) BeginProvision(ctx context.Context, id, region, key, host string, port int, now time.Time) error {
	r, ok := regions.Lookup(region)
	if !ok || r.Status != "active" || key == "" || host == "" {
		return errors.New("перевірте регіон і маршрут")
	}
	if err := ValidateDeviceProxy(DeviceMetaUpdate{ProxyEnvKey: key, WiFiProxyHost: host, WiFiProxyPort: port}); err != nil {
		return err
	}
	var current string
	if err := s.reader.QueryRowContext(ctx, `SELECT proxy_env_key FROM android_devices WHERE id=?`, id).Scan(&current); err != nil {
		return err
	}
	if err := usableProxy(ctx, s.reader, key, current); err != nil {
		return err
	}
	return s.changeOnboarding(ctx, `UPDATE android_devices SET onboarding_managed=1,onboarding_stage='detected',
 provision_report_json='[]',manual_login_confirmed=0,warmup_days_done=0,last_warmup_at=NULL,last_check_day='',
 cloned_profile_from='',geo_tag=?1,proxy_env_key=?2,wifi_proxy_host=?3,wifi_proxy_port=?4,updated_at=?5
 WHERE id=?6 AND status='BUSY' AND NOT EXISTS(SELECT 1 FROM android_devices WHERE id<>?6 AND
 (proxy_env_key=?2 OR wifi_proxy_port=?4))`, r.Code, key, host, port, FormatTime(now), id)
}

func checkReport(checks []ProvisionCheck) (string, error) {
	for _, v := range checks {
		switch v.Status {
		case "ok", "warn", "skipped_oem", "fail":
		default:
			return "", errors.New("невідомий статус перевірки")
		}
	}
	if checks == nil {
		checks = []ProvisionCheck{}
	}
	b, err := json.Marshal(checks)
	return string(b), err
}

func (s *Store) RecordProvision(ctx context.Context, id, stage, profile string, checks []ProvisionCheck, now time.Time) error {
	if stage != "detected" && stage != "provisioned" && stage != "awaiting_login" {
		return errors.New("невірний етап")
	}
	raw, err := checkReport(checks)
	if err != nil {
		return err
	}
	return s.changeOnboarding(ctx, `UPDATE android_devices SET onboarding_stage=?,cloned_profile_from=?,
 provision_report_json=?,updated_at=? WHERE id=? AND status='BUSY' AND onboarding_managed=1`,
		stage, profile, raw, FormatTime(now), id)
}

func (s *Store) ConfirmLogin(ctx context.Context, id string, now time.Time) error {
	return s.changeOnboarding(ctx, `UPDATE android_devices SET onboarding_stage='warming_up',
 manual_login_confirmed=1,updated_at=? WHERE id=? AND status='ONLINE' AND onboarding_stage='awaiting_login'`, FormatTime(now), id)
}

func (s *Store) SetWarmupTarget(ctx context.Context, id string, days int, now time.Time) error {
	if days < 1 || days > 30 {
		return errors.New("оберіть 1–30 днів")
	}
	return s.changeOnboarding(ctx, `UPDATE android_devices SET warmup_target_days=?1,updated_at=?2,
 onboarding_stage=CASE WHEN manual_login_confirmed=0 THEN onboarding_stage
 WHEN warmup_days_done>=?1 THEN 'ready' ELSE 'warming_up' END
 WHERE id=?3 AND status!='BUSY'`, days, FormatTime(now), id)
}

// CompleteWarmup credits at most one successful readiness check per regional calendar day.
func (s *Store) CompleteWarmup(ctx context.Context, id string, now time.Time) error {
	o, err := s.Onboarding(ctx, id)
	if err != nil {
		return err
	}
	r, ok := regions.Lookup(o.Region)
	if !ok || r.Status != "active" {
		return errors.New("регіон неактивний")
	}
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return err
	}
	return s.changeOnboarding(ctx, `UPDATE android_devices SET warmup_days_done=warmup_days_done+1,
 last_warmup_at=?1,last_check_day=?2,updated_at=?1,onboarding_stage=CASE
 WHEN warmup_days_done+1>=warmup_target_days THEN 'ready' ELSE 'warming_up' END
 WHERE id=?3 AND status='BUSY' AND onboarding_stage='warming_up' AND manual_login_confirmed=1
 AND last_check_day<?2 AND geo_tag=?4`, FormatTime(now), now.In(loc).Format(time.DateOnly), id, r.Code)
}

func (s *Store) WarmingDevices(ctx context.Context) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT id FROM android_devices WHERE status='ONLINE' AND onboarding_stage='warming_up' ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) SetFeedAutopilot(ctx context.Context, id string, enabled bool, now time.Time) error {
	return s.changeOnboarding(ctx, `UPDATE brand_feeds SET auto_autopilot=?,updated_at=? WHERE id=?`, enabled, FormatTime(now), id)
}

func (s *Store) SetQCAutoRetry(ctx context.Context, id string, enabled bool, now time.Time) error {
	return s.changeOnboarding(ctx, `UPDATE brands SET qc_auto_retry=?,updated_at=? WHERE id=?`, enabled, FormatTime(now), id)
}

func (s *Store) QCAutoRetry(ctx context.Context, id string) (bool, error) {
	var enabled bool
	err := s.reader.QueryRowContext(ctx, "SELECT qc_auto_retry FROM brands WHERE id=?", id).Scan(&enabled)
	return enabled, err
}
