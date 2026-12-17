package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"farms/internal/models"
)

var (
	profileOverridePattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}(\.json)?$`)
	androidPackagePattern  = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)
)

// AndroidDevice mirrors a row in android_devices.
type AndroidDevice struct {
	ID              string   `json:"id"`
	Serial          string   `json:"serial"`
	Label           string   `json:"label"`
	Model           string   `json:"model"`
	AndroidVersion  string   `json:"android_version"`
	GeoTag          string   `json:"geo_tag"`
	ProfileOverride string   `json:"profile_override"`
	Status          string   `json:"status"`
	BatteryPct      *int     `json:"battery_pct,omitempty"`
	TemperatureC    *float64 `json:"temperature_c,omitempty"`
	LastSeenAt      *string  `json:"last_seen_at,omitempty"`
	LastError       string   `json:"last_error"`
	LastScreenshot  string   `json:"-"`
	ProxyEnvKey     string   `json:"proxy_env_key"`
	WiFiProxyHost   string   `json:"wifi_proxy_host"`
	WiFiProxyPort   int      `json:"wifi_proxy_port"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}

// AccountBindingSummary summarizes an account bound to an Android device.
type AccountBindingSummary struct {
	AccountID  string `json:"account_id"`
	Platform   string `json:"platform"`
	Handle     string `json:"handle"`
	BrandName  string `json:"brand_name"`
	AppPackage string `json:"app_package"`
}

// AndroidDeviceView combines device telemetry, safe screenshot availability, and bound accounts.
type AndroidDeviceView struct {
	AndroidDevice
	HasScreenshot bool                    `json:"has_screenshot"`
	Accounts      []AccountBindingSummary `json:"accounts"`
}

// ScannedDevice represents one ADB probe result passed into UpsertScannedDevices.
type ScannedDevice struct {
	Serial         string   `json:"serial"`
	State          string   `json:"state"`
	Model          string   `json:"model"`
	AndroidVersion string   `json:"android_version"`
	BatteryPct     *int     `json:"battery_pct"`
	TemperatureC   *float64 `json:"temperature_c"`
	Error          string   `json:"error"`
}

// DeviceMetaUpdate updates editable device metadata and operator status.
type DeviceMetaUpdate struct {
	Label           string `json:"label"`
	GeoTag          string `json:"geo_tag"`
	ProfileOverride string `json:"profile_override"`
	Status          string `json:"status"`
	ProxyEnvKey     string `json:"proxy_env_key"`
	WiFiProxyHost   string `json:"wifi_proxy_host"`
	WiFiProxyPort   int    `json:"wifi_proxy_port"`
}

// DefaultAppPackage returns the default Android package name for a platform.
func DefaultAppPackage(platform string) string {
	switch platform {
	case "tiktok":
		return "com.zhiliaoapp.musically"
	case "youtube":
		return "com.google.android.youtube"
	case "instagram":
		return "com.instagram.android"
	default:
		return ""
	}
}

// UpsertScannedDevices synchronizes ADB scan results without erasing PAUSED, ACTION_REQUIRED, or BUSY states.
func (s *Store) UpsertScannedDevices(ctx context.Context, scanned []ScannedDevice, now time.Time) ([]AndroidDevice, error) {
	ts := FormatTime(now)
	seen := make(map[string]struct{}, len(scanned))

	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		for _, item := range scanned {
			serial := strings.TrimSpace(item.Serial)
			if serial == "" || strings.HasPrefix(serial, "-") {
				return fmt.Errorf("некоректний ADB serial %q", item.Serial)
			}
			seen[serial] = struct{}{}
			online := item.State == "device"
			var existingID, curStatus, curLabel string
			selErr := conn.QueryRowContext(ctx,
				`SELECT id, status, label FROM android_devices WHERE serial = ?`, serial).
				Scan(&existingID, &curStatus, &curLabel)
			if errors.Is(selErr, sql.ErrNoRows) {
				id := "dev_" + shortHashHex(serial, 10)
				label := strings.TrimSpace(item.Model)
				if label == "" {
					label = serial
				}
				status := "OFFLINE"
				var lastSeen any
				lastErr := strings.TrimSpace(item.Error)
				if online {
					status = "ONLINE"
					lastSeen = ts
				} else if lastErr == "" && item.State != "" {
					lastErr = "ADB стан: " + item.State
				}
				_, err := conn.ExecContext(ctx, `
INSERT INTO android_devices(id, serial, label, model, android_version, status, battery_pct, temperature_c, last_seen_at, last_error, created_at, updated_at)
VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					id, serial, label, strings.TrimSpace(item.Model), strings.TrimSpace(item.AndroidVersion),
					status, item.BatteryPct, item.TemperatureC, lastSeen, lastErr, ts, ts)
				if err != nil {
					return err
				}
				continue
			}
			if selErr != nil {
				return selErr
			}

			nextStatus := curStatus
			lastErr := strings.TrimSpace(item.Error)
			var lastSeen any
			if online {
				lastSeen = ts
				if curStatus == "OFFLINE" || curStatus == "ONLINE" {
					nextStatus = "ONLINE"
					lastErr = ""
				}
			} else {
				if curStatus == "ONLINE" {
					nextStatus = "OFFLINE"
				}
				if lastErr == "" && item.State != "" {
					lastErr = "ADB стан: " + item.State
				}
			}
			if curLabel == "" {
				curLabel = strings.TrimSpace(item.Model)
				if curLabel == "" {
					curLabel = serial
				}
			}
			_, err := conn.ExecContext(ctx, `
UPDATE android_devices SET
	label = ?,
	model = COALESCE(NULLIF(?, ''), model),
	android_version = COALESCE(NULLIF(?, ''), android_version),
	status = ?,
	battery_pct = COALESCE(?, battery_pct),
	temperature_c = COALESCE(?, temperature_c),
	last_seen_at = COALESCE(?, last_seen_at),
	last_error = CASE WHEN ? IN ('ACTION_REQUIRED','PAUSED') AND last_error != '' THEN last_error ELSE ? END,
	updated_at = ?
WHERE id = ?`,
				curLabel, strings.TrimSpace(item.Model), strings.TrimSpace(item.AndroidVersion),
				nextStatus, item.BatteryPct, item.TemperatureC, lastSeen, curStatus, lastErr, ts, existingID)
			if err != nil {
				return err
			}
		}

		rows, err := conn.QueryContext(ctx, `SELECT id, serial FROM android_devices WHERE status = 'ONLINE'`)
		if err != nil {
			return err
		}
		var stale []string
		for rows.Next() {
			var id, ser string
			if err := rows.Scan(&id, &ser); err != nil {
				_ = rows.Close()
				return err
			}
			if _, ok := seen[ser]; !ok {
				stale = append(stale, id)
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()

		for _, id := range stale {
			if _, err := conn.ExecContext(ctx,
				`UPDATE android_devices SET status='OFFLINE', updated_at=? WHERE id=? AND status='ONLINE'`,
				ts, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	views, err := s.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]AndroidDevice, 0, len(views))
	for _, v := range views {
		out = append(out, v.AndroidDevice)
	}
	return out, nil
}

const androidDeviceSelectCols = `id, serial, label, model, android_version, geo_tag, profile_override, status,
       battery_pct, temperature_c, last_seen_at, last_error, last_screenshot,
       proxy_env_key, wifi_proxy_host, wifi_proxy_port, created_at, updated_at`

func scanAndroidDevice(r rowScanner) (AndroidDevice, error) {
	var d AndroidDevice
	err := r.Scan(
		&d.ID, &d.Serial, &d.Label, &d.Model, &d.AndroidVersion, &d.GeoTag, &d.ProfileOverride,
		&d.Status, &d.BatteryPct, &d.TemperatureC, &d.LastSeenAt, &d.LastError, &d.LastScreenshot,
		&d.ProxyEnvKey, &d.WiFiProxyHost, &d.WiFiProxyPort, &d.CreatedAt, &d.UpdatedAt,
	)
	return d, err
}

// ListDevices returns all registered Android devices together with their bound accounts.
func (s *Store) ListDevices(ctx context.Context) ([]AndroidDeviceView, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT `+androidDeviceSelectCols+` FROM android_devices ORDER BY label ASC, serial ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var devices []AndroidDeviceView
	idxByID := make(map[string]int)
	for rows.Next() {
		d, sErr := scanAndroidDevice(rows)
		if sErr != nil {
			return nil, sErr
		}
		idxByID[d.ID] = len(devices)
		devices = append(devices, AndroidDeviceView{
			AndroidDevice: d,
			HasScreenshot: strings.TrimSpace(d.LastScreenshot) != "",
			Accounts:      []AccountBindingSummary{},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	bRows, err := s.reader.QueryContext(ctx, `
SELECT adb.device_id, pa.id, pa.platform, pa.handle, b.name, adb.app_package
FROM account_device_bindings adb
JOIN platform_accounts pa ON pa.id = adb.account_id
JOIN brands b ON b.id = pa.brand_id
ORDER BY pa.platform ASC, pa.handle ASC`)
	if err != nil {
		return nil, err
	}
	defer bRows.Close()

	for bRows.Next() {
		var devID string
		var sum AccountBindingSummary
		if err := bRows.Scan(&devID, &sum.AccountID, &sum.Platform, &sum.Handle, &sum.BrandName, &sum.AppPackage); err != nil {
			return nil, err
		}
		if idx, ok := idxByID[devID]; ok {
			devices[idx].Accounts = append(devices[idx].Accounts, sum)
		}
	}
	return devices, bRows.Err()
}

// GetDevice loads one device by its ID or ADB serial.
func (s *Store) GetDevice(ctx context.Context, idOrSerial string) (AndroidDevice, error) {
	key := strings.TrimSpace(idOrSerial)
	return scanAndroidDevice(s.reader.QueryRowContext(ctx, `SELECT `+androidDeviceSelectCols+` FROM android_devices WHERE id = ? OR serial = ?`, key, key))
}

// UpdateDeviceMeta updates editable device fields and allowed operator statuses (ONLINE|OFFLINE|PAUSED).
func (s *Store) UpdateDeviceMeta(ctx context.Context, id string, upd DeviceMetaUpdate, now time.Time) (AndroidDevice, error) {
	if !models.IsValidSafeID(id) {
		return AndroidDevice{}, errors.New("некоректний device ID")
	}
	upd.Label = strings.TrimSpace(upd.Label)
	upd.GeoTag = strings.TrimSpace(upd.GeoTag)
	upd.ProfileOverride = strings.TrimSpace(upd.ProfileOverride)
	upd.Status = strings.TrimSpace(upd.Status)

	if upd.ProfileOverride != "" && !profileOverridePattern.MatchString(upd.ProfileOverride) {
		return AndroidDevice{}, errors.New("profile_override має містити лише безпечне ім'я .json файлу")
	}
	if upd.Status != "" && upd.Status != "ONLINE" && upd.Status != "OFFLINE" && upd.Status != "PAUSED" {
		return AndroidDevice{}, errors.New("статус пристрою можна змінити лише на ONLINE, OFFLINE або PAUSED")
	}
	if err := validateDeviceProxy(&upd); err != nil {
		return AndroidDevice{}, err
	}

	ts := FormatTime(now)
	err := s.WithWriteTx(ctx, func(conn *sql.Conn) error {
		var curStatus, curLabel string
		if err := conn.QueryRowContext(ctx, `SELECT status, label FROM android_devices WHERE id = ?`, id).Scan(&curStatus, &curLabel); err != nil {
			return err
		}
		if curStatus == "BUSY" && upd.Status != "" && upd.Status != "BUSY" {
			return errors.New("пристрій зараз зайнятий іншою ADB-операцією (BUSY)")
		}
		nextStatus := curStatus
		clearErr := false
		if upd.Status != "" {
			nextStatus = upd.Status
			if curStatus == "ACTION_REQUIRED" || nextStatus == "ONLINE" {
				clearErr = true
			}
		}
		if upd.Label == "" {
			upd.Label = curLabel
		}
		_, err := conn.ExecContext(ctx, `
UPDATE android_devices
SET label = ?, geo_tag = ?, profile_override = ?, status = ?,
    proxy_env_key = ?, wifi_proxy_host = ?, wifi_proxy_port = ?,
    last_error = CASE WHEN ? THEN '' ELSE last_error END,
    updated_at = ?
WHERE id = ?`, upd.Label, upd.GeoTag, upd.ProfileOverride, nextStatus, upd.ProxyEnvKey, upd.WiFiProxyHost, upd.WiFiProxyPort, clearErr, ts, id)
		return err
	})
	if err != nil {
		return AndroidDevice{}, err
	}
	return s.GetDevice(ctx, id)
}
