// Package devices manages physical Android devices via ADB, exclusivity locks, and scrcpy.
package devices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/orchestrator"
)

var (
	defaultDevicePools = orchestrator.NewPools(1, 2, 2)
	safeSerialPattern  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,64}$`)
)

// ExecuteFunc abstracts calling adb_android for unit tests.
type ExecuteFunc func(ctx context.Context, root, adbBin string, locks []orchestrator.LockKey, beforePublish func(context.Context) error, jobID string, payload map[string]any) (map[string]any, error)

// Notifier matches telegram.Bot.Notify without creating a hard dependency.
type Notifier interface {
	Notify(ctx context.Context, key, text, id string)
}

// Service coordinates ADB device scanning, UI calibration dumps, and ADB publishing.
type Service struct {
	Root    string
	Store   *db.Store
	Config  config.Config
	Pools   *orchestrator.Pools
	Bot     Notifier
	Execute ExecuteFunc
	Now     func() time.Time
}

// DumpResult contains paths created by `dump_ui`.
type DumpResult struct {
	DeviceID     string   `json:"device_id"`
	Serial       string   `json:"serial"`
	BatteryPct   *int     `json:"battery_pct,omitempty"`
	TemperatureC *float64 `json:"temperature_c,omitempty"`
	Screenshot   string   `json:"screenshot"`
	XMLPath      string   `json:"xml_path"`
}

// PublishRequest describes one video upload routed to adb_android.
type PublishRequest struct {
	PublicationID string
	AccountID     string
	AccountHandle string
	DeviceID      string
	Platform      string
	AppPackage    string
	Visibility    string
	VideoPath     string
	Title         string
	Description   string
	Commit        func(context.Context) error
}

// PublishOutcome summarizes an adb_android publish attempt.
type PublishOutcome struct {
	State        string
	Link         string
	Screenshot   string
	XMLPath      string
	Reason       string
	RetryAfter   time.Duration // set when nothing was sent, so the slot may simply be repeated later
	BatteryPct   *int
	TemperatureC *float64
}

// Waiting times before the next attempt. A hot or discharged phone needs longer than a busy one.
const (
	hardwareRetry = 20 * time.Minute
	busyRetry     = 5 * time.Minute
)

func deferred(reason string, after time.Duration) (PublishOutcome, error) {
	return PublishOutcome{State: "DEFERRED", Reason: reason, RetryAfter: after}, errors.New(reason)
}

// Scan probes connected ADB devices and synchronizes telemetry in SQLite.
func (s *Service) Scan(ctx context.Context) ([]db.AndroidDevice, error) {
	root, _, execFn, now := s.initDefaults()
	adbBin, _ := ToolAvailability(root, s.Config)
	if adbBin == "" && s.Execute == nil {
		return nil, errors.New("ADB не встановлено. Вкажіть шлях до нього в «Налаштування → Компоненти і TTS»")
	}
	data, err := execFn(ctx, root, adbBin, nil, nil, "adb_scan", map[string]any{"action": "scan", "adb_bin": adbBin})
	if err != nil {
		return nil, err
	}
	raw, _ := json.Marshal(data["devices"])
	var scanned []db.ScannedDevice
	if err := json.Unmarshal(raw, &scanned); err != nil {
		return nil, fmt.Errorf("некоректна відповідь scan: %w", err)
	}
	return s.Store.UpsertScannedDevices(ctx, scanned, now)
}

// Probe reads one device, never synchronizing or changing the status of any phone.
func (s *Service) Probe(ctx context.Context, dev db.AndroidDevice, expected string) (map[string]any, error) {
	root, pools, execFn, _ := s.initDefaults()
	adb, _ := ToolAvailability(root, s.Config)
	if dev.Status == "BUSY" {
		return nil, errors.New("телефон зайнятий")
	}
	if adb == "" && s.Execute == nil {
		return nil, errors.New("ADB не встановлено")
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return nil, err
	}
	defer release()
	return execFn(ctx, root, adb, nil, nil, "health_"+dev.ID, map[string]any{
		"action": "health", "adb_bin": adb, "serial": dev.Serial, "host_port": expected,
	})
}

// DumpUI captures a calibration screenshot and UIAutomator XML into logs/devices/.
func (s *Service) DumpUI(ctx context.Context, idOrSerial string) (DumpResult, error) {
	root, pools, execFn, now := s.initDefaults()
	adbBin, _ := ToolAvailability(root, s.Config)
	if adbBin == "" && s.Execute == nil {
		return DumpResult{}, errors.New("ADB не встановлено. Вкажіть шлях до нього в «Налаштування → Компоненти і TTS»")
	}
	dev, err := s.Store.GetDevice(ctx, idOrSerial)
	if err != nil {
		return DumpResult{}, fmt.Errorf("пристрій %q не знайдено: %w", idOrSerial, err)
	}
	if dev.Status == "BUSY" {
		return DumpResult{}, errors.New("пристрій зараз зайнятий (BUSY)")
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return DumpResult{}, err
	}
	defer release()

	logsDir := filepath.Join(root, "logs", "devices")
	data, err := execFn(ctx, root, adbBin, nil, nil, "dump_"+dev.ID, map[string]any{
		"action":   "dump_ui",
		"serial":   dev.Serial,
		"logs_dir": logsDir,
		"adb_bin":  adbBin,
	})
	if err != nil {
		return DumpResult{}, err
	}
	shot, _ := data["screenshot"].(string)
	xmlPath, _ := data["xml_path"].(string)
	bat, tempC := parseTelemetry(data)
	_ = s.Store.UpdateDeviceDump(ctx, dev.ID, shot, bat, tempC, now)
	return DumpResult{
		DeviceID:     dev.ID,
		Serial:       dev.Serial,
		BatteryPct:   bat,
		TemperatureC: tempC,
		Screenshot:   shot,
		XMLPath:      xmlPath,
	}, nil
}

// Publish locks a physical device exclusively and executes the adb_android profile flow.
func (s *Service) Publish(ctx context.Context, req PublishRequest) (PublishOutcome, error) {
	androidCfg, err := s.Config.AndroidPublisher()
	if err != nil {
		return PublishOutcome{}, err
	}
	root, pools, execFn, now := s.initDefaults()
	adbBin, _ := ToolAvailability(root, s.Config)
	if adbBin == "" && s.Execute == nil {
		return PublishOutcome{State: "ACTION_REQUIRED", Reason: "ADB не встановлено"}, errors.New("ADB не встановлено")
	}
	dev, err := s.Store.GetDevice(ctx, req.DeviceID)
	if err != nil {
		return PublishOutcome{State: "ACTION_REQUIRED", Reason: "пристрій не знайдено"}, err
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return deferred("Телефон "+dev.Label+" зайнятий іншою операцією", busyRetry)
	}
	defer release()
	shared, err := s.Store.DeviceChannels(ctx, dev.ID, req.Platform)
	if err != nil {
		return PublishOutcome{}, err
	}

	owner, err := s.Store.LockDevice(dev.ID)
	if err != nil {
		return deferred("Телефон "+dev.Label+" зайнятий іншою операцією", busyRetry)
	}
	defer owner.Release()
	claimed, err := s.Store.ClaimDeviceBusy(ctx, dev.ID, now)
	if err != nil {
		return PublishOutcome{}, err
	}
	if !claimed {
		return deferred("Телефон "+dev.Label+" зайнятий або не на зв'язку", busyRetry)
	}
	released := false
	defer func() {
		if !released {
			_ = s.Store.ReleaseDeviceFromBusy(context.WithoutCancel(ctx), dev.ID, "ONLINE", "", "", nil, nil, now)
		}
	}()

	// Re-read after the BUSY claim. A concurrent provision could have changed the route.
	current, err := s.Store.GetDevice(ctx, dev.ID)
	if err != nil {
		return PublishOutcome{}, err
	}
	dev = current
	onboard, err := s.Store.Onboarding(ctx, dev.ID)
	if err != nil {
		return PublishOutcome{}, err
	}
	if onboard.Managed {
		if onboard.Stage != "ready" || !onboard.Confirmed {
			return deferred("Телефон ще не готовий", hardwareRetry)
		}
		ip, err := VerifyExit(ctx, dev)
		if err != nil {
			return deferred("Не підтверджено вихідний IP", hardwareRetry)
		}
		// The channel passport shows the last confirmed exit address of the phone's proxy.
		_ = s.Store.RecordProxyIP(context.WithoutCancel(ctx), dev.ProxyEnvKey, ip, time.Now().UTC())
		if dev.ProfileOverride == "" && onboard.Profile != "" {
			if onboard.Profile != ModelProfile(root, dev.Model) {
				return deferred("Перевірте профіль моделі", hardwareRetry)
			}
			if matchesProfile(root, onboard.Profile, req.Platform, req.AppPackage) {
				dev.ProfileOverride = onboard.Profile
			}
		}
	}
	if err := ensureProxy(ctx, root, adbBin, execFn, dev); err != nil {
		reason := "Проксі телефону не застосовано: " + err.Error()
		s.notify(ctx, "device:"+dev.Serial, fmt.Sprintf("PROXY · %s (%s)\n%s", dev.Label, dev.Serial, reason))
		return deferred(reason, hardwareRetry)
	}

	payload := map[string]any{
		"action":           "publish",
		"serial":           dev.Serial,
		"platform":         req.Platform,
		"app_package":      req.AppPackage,
		"visibility":       req.Visibility,
		"video":            req.VideoPath,
		"title":            req.Title,
		"description":      req.Description,
		"expected_handle":  req.AccountHandle,
		"require_profile":  shared > 1,
		"profile_override": dev.ProfileOverride,
		"profiles_dir":     filepath.Join(root, "config", "android_profiles"),
		"logs_dir":         filepath.Join(root, "logs", "devices"),
		"adb_bin":          adbBin,
		"min_battery_pct":  androidCfg.MinBatteryPct,
		"max_temp_c":       androidCfg.MaxTempC,
	}

	data, runErr := execFn(ctx, root, adbBin, nil, req.Commit, req.PublicationID, payload)
	bat, tempC := parseTelemetry(data)
	status, _ := data["status"].(string)
	shot, _ := data["screenshot"].(string)
	xmlPath, _ := data["xml_path"].(string)
	reason, _ := data["reason"].(string)
	link, _ := data["published_url"].(string)
	if status == "PUBLISHED" && runErr == nil {
		link, err = db.PostURL(req.Platform, req.AccountHandle, link)
		if err != nil || req.Visibility == "draft" {
			status = "ACTION_REQUIRED"
			reason = "Перевірте фактичний результат на пристрої та підтвердьте URL вручну"
		}
	}
	if status == "DRAFT_UPLOADED" && req.Visibility != "draft" {
		status = "ACTION_REQUIRED"
		reason = "Перевірте видимість на пристрої"
	}

	// Both states are reported before the upload starts: the post does not exist anywhere yet.
	if status == "HARDWARE_PAUSED" || status == "OFFLINE" {
		next, title, wait := "ONLINE", "HARDWARE PAUSE", hardwareRetry
		if status == "OFFLINE" {
			next, title, wait = "OFFLINE", "OFFLINE", busyRetry
		}
		if reason == "" {
			reason = "Телефон тимчасово недоступний"
		}
		_ = s.Store.ReleaseDeviceFromBusy(context.WithoutCancel(ctx), dev.ID, next, reason, "", bat, tempC, now)
		released = true
		s.notify(ctx, "device:"+dev.Serial, fmt.Sprintf("%s · %s (%s)\n%s", title, dev.Label, dev.Serial, reason))
		outcome, err := deferred(reason, wait)
		outcome.BatteryPct, outcome.TemperatureC = bat, tempC
		return outcome, err
	}

	if runErr != nil || (status != "PUBLISHED" && status != "DRAFT_UPLOADED") {
		if reason == "" && runErr != nil {
			reason = runErr.Error()
		}
		if reason == "" {
			reason = "ACTION_REQUIRED на Android-пристрої"
		}
		_ = s.Store.ReleaseDeviceFromBusy(context.WithoutCancel(ctx), dev.ID, "ACTION_REQUIRED", reason, shot, bat, tempC, now)
		released = true
		msg := fmt.Sprintf("ACTION_REQUIRED · пристрій %s (%s) · акаунт %s (%s)\n%s",
			dev.Label, dev.Serial, req.AccountHandle, req.AccountID, reason)
		if shot != "" {
			msg += "\nСкріншот: " + shot
		}
		s.notify(ctx, "device:"+dev.Serial, msg)
		return PublishOutcome{
			State:        "ACTION_REQUIRED",
			Screenshot:   shot,
			XMLPath:      xmlPath,
			Reason:       reason,
			BatteryPct:   bat,
			TemperatureC: tempC,
		}, errors.New(reason)
	}

	_ = s.Store.ReleaseDeviceFromBusy(context.WithoutCancel(ctx), dev.ID, "ONLINE", "", "", bat, tempC, now)
	released = true
	s.notify(ctx, "posted:"+req.PublicationID, fmt.Sprintf("%s · %s (%s) · %s", status, req.AccountHandle, dev.Label, req.PublicationID))
	return PublishOutcome{
		State:        status,
		Link:         link,
		BatteryPct:   bat,
		TemperatureC: tempC,
	}, nil
}

func (s *Service) initDefaults() (string, *orchestrator.Pools, ExecuteFunc, time.Time) {
	root := s.Root
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	pools := s.Pools
	if pools == nil {
		pools = defaultDevicePools
	}
	execFn := s.Execute
	if execFn == nil {
		execFn = defaultExecute
	}
	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now()
	}
	return root, pools, execFn, now
}

func (s *Service) notify(ctx context.Context, key, msg string) {
	if s.Bot != nil {
		s.Bot.Notify(ctx, key, msg, "")
	}
}
