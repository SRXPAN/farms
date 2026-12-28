package devices

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"farms/internal/db"
	"farms/internal/orchestrator"
	"farms/internal/regions"
)

type APK struct {
	Name    string `json:"name"`
	File    string `json:"file"`
	Present bool   `json:"present"`
}

func LocalAPKs(root string) []APK {
	dir := filepath.Join(root, "tools", "apks")
	folder, err := os.Lstat(dir)
	var list []APK
	for _, name := range []string{"ADBKeyboard", "TikTok", "YouTube", "Instagram"} {
		file := name + ".apk"
		st, e := os.Lstat(filepath.Join(dir, file))
		list = append(list, APK{name, file, err == nil && folder.IsDir() && e == nil && st.Mode().IsRegular()})
	}
	return list
}

var modelUnsafe = regexp.MustCompile("[^a-z0-9_-]+")

// ModelProfile returns a local calibration filename only, never another device's accounts or state.
func ModelProfile(root, model string) string {
	slug := strings.Trim(modelUnsafe.ReplaceAllString(strings.ToLower(model), "_"), "_-")
	if slug == "" || len(slug) > 64 || strings.HasSuffix(slug, "_default") {
		return ""
	}
	file := slug + ".json"
	path := filepath.Join(root, "config", "android_profiles", file)
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return ""
	}
	raw, err := os.ReadFile(path)
	var profile struct{ Steps []struct{ Action string } }
	if err != nil || json.Unmarshal(raw, &profile) != nil || len(profile.Steps) == 0 {
		return ""
	}
	for _, step := range profile.Steps {
		if step.Action == "" {
			return ""
		}
	}
	return file
}

// A model may run several apps. Only use its calibration for the declared app.
func matchesProfile(root, file, platform, pkg string) bool {
	raw, err := os.ReadFile(filepath.Join(root, "config", "android_profiles", file))
	var header struct {
		Platform string `json:"platform"`
		Package  string `json:"app_package"`
	}
	return err == nil && json.Unmarshal(raw, &header) == nil &&
		header.Platform != "" && header.Platform == platform && header.Package == pkg && pkg != ""
}

type exitProbe func(context.Context, db.AndroidDevice) (string, error)

type setupSession struct {
	dev       db.AndroidDevice
	now       time.Time
	battery   *int
	temp      *float64
	lastError string
}

// Publish uses the same lock order. Re-read the route after the DB claim, even
// when another process completed its work between GetDevice and ClaimDeviceBusy.
func (s *Service) withPhone(ctx context.Context, id string, fn func(*setupSession) error) (err error) {
	_, pools, _, now := s.initDefaults()
	dev, err := s.Store.GetDevice(ctx, id)
	if err != nil || dev.ID != id || !safeSerialPattern.MatchString(dev.Serial) || strings.HasPrefix(dev.Serial, "-") {
		return errors.New("пристрій не знайдено, повторіть сканування")
	}
	release, err := pools.AcquireOrdered(ctx, orchestrator.ADBDeviceLock(dev.Serial))
	if err != nil {
		return err
	}
	defer release()
	owner, err := s.Store.LockDevice(id)
	if err != nil {
		return err
	}
	defer owner.Release()
	claimed, err := s.Store.ClaimDeviceBusy(ctx, id, now)
	if err != nil {
		return err
	}
	if !claimed {
		return errors.New("телефон зайнятий або не в мережі")
	}
	run := &setupSession{now: now}
	defer func() {
		_, _, _, end := s.initDefaults()
		err = errors.Join(err, s.Store.ReleaseDeviceFromBusy(context.WithoutCancel(ctx), id, "ONLINE", run.lastError, "", run.battery, run.temp, end))
	}()
	run.dev, err = s.Store.GetDevice(ctx, id)
	if err != nil || run.dev.Serial != dev.Serial || run.dev.Status != "BUSY" {
		return errors.New("потрібне повторне сканування")
	}
	return fn(run)
}

func (s *Service) Provision(ctx context.Context, id, region, key string, refreshGateway func() error) error {
	return s.provision(ctx, id, region, key, refreshGateway, VerifyExit)
}

func (s *Service) provision(ctx context.Context, id, region, key string, refreshGateway func() error, verify exitProbe) error {
	r, ok := regions.Lookup(region)
	if !ok || r.Status != "active" {
		return errors.New("виберіть активний регіон")
	}
	if raw, err := s.Config.Proxy(key); err != nil || raw == "" {
		return errors.New("перевірте адресу проксі у «Налаштування → Підключення»")
	}
	if _, err := s.Config.Android(); err != nil {
		return err
	}

	return s.withPhone(ctx, id, func(run *setupSession) error {
		if err := s.reserveRoute(ctx, run, r.Code, key); err != nil {
			return err
		}
		stage, profile := "detected", ""
		var checks []db.ProvisionCheck
		cleanup, err := s.openGateway(ctx, run.dev, refreshGateway)
		if err != nil {
			checks = append(checks, db.ProvisionCheck{Key: "gateway", Status: "fail", Detail: "Перевірте sing-box і порт"})
			err = errors.New("шлюз sing-box недоступний")
		} else {
			defer cleanup()
			checks, err = s.checkPhone(ctx, run, "provision", verify)
			if err != nil && len(checks) > 0 && checks[len(checks)-1].Key == "exit" {
				stage = "provisioned"
			}
		}
		if err == nil {
			stage = "awaiting_login"
			profile = ModelProfile(s.Root, run.dev.Model)
			if profile != "" {
				checks = append(checks, db.ProvisionCheck{Key: "profile", Status: "ok", Detail: profile})
			} else {
				checks = append(checks, db.ProvisionCheck{Key: "profile", Status: "warn", Detail: "Потрібне калібрування моделі"})
			}
		} else {
			run.lastError = err.Error()
		}
		_, _, _, end := s.initDefaults()
		return errors.Join(err, s.Store.RecordProvision(context.WithoutCancel(ctx), id, stage, profile, checks, end))
	})
}

// Allowlist the adapter response before persistence. Raw adb output, upstream
// credentials and the observed IP never enter the onboarding report.
func (s *Service) checkPhone(ctx context.Context, run *setupSession, action string, verify exitProbe) ([]db.ProvisionCheck, error) {
	root, _, execute, _ := s.initDefaults()
	adb, _ := ToolAvailability(root, s.Config)
	a, err := s.Config.Android()
	address, addrErr := hostPort(run.dev)
	fail := func() ([]db.ProvisionCheck, error) {
		return []db.ProvisionCheck{{Key: "adb", Status: "fail", Detail: "Перевірте ADB і підключення"}}, errors.New("телефон не підтвердив готовність через ADB")
	}
	if err != nil || addrErr != nil || (adb == "" && s.Execute == nil) {
		return fail()
	}
	region, _ := regions.Lookup(run.dev.GeoTag)
	data, err := execute(ctx, root, adb, nil, nil, proxyJob(action, run.dev), map[string]any{
		"timezone": region.Timezone,
		"action":   action, "serial": run.dev.Serial, "model": run.dev.Model, "host_port": address,
		"adb_bin": adb, "min_battery_pct": a.MinBatteryPct, "max_temp_c": a.MaxTempC,
	})
	if err != nil {
		return fail()
	}
	run.battery, run.temp = parseTelemetry(data)
	raw, err := json.Marshal(data["checks"])
	var report []db.ProvisionCheck
	if err != nil || json.Unmarshal(raw, &report) != nil || len(report) == 0 {
		return fail()
	}
	expected := []string{"identity", "battery", "wifi_proxy", "route"}
	if action == "provision" {
		expected = append(expected, "ADBKeyboard", "TikTok", "YouTube", "Instagram", "brightness", "stay_on", "keyboard", "timezone", "location")
	}
	if len(report) > len(expected) {
		return fail()
	}
	var failed string
	for i, c := range report {
		if c.Key != expected[i] {
			return fail()
		}
		switch c.Status {
		case "ok":
		case "warn", "skipped_oem":
			if i < 4 {
				return fail()
			}
		case "fail":
			if failed == "" {
				failed = c.Key
			}
		default:
			return fail()
		}
		report[i].Detail = map[string]string{
			"missing": "Немає локального APK", "present": "Уже встановлено", "same": "Версія збігається",
			"installed": "Встановлено", "newer": "На телефоні новіша версія", "invalid": "Перевірте APK і пакет",
			"install": "Помилка встановлення",
			"manual":  "Перевірте налаштування вручну", "on": "Увімкнено", "off": "Вимкнено",
		}[c.Detail]
	}
	if failed != "" {
		return report, errors.New("не пройдено перевірку " + failed)
	}
	if data["status"] != "OK" || len(report) != len(expected) || run.battery == nil || *run.battery < a.MinBatteryPct || *run.battery > 100 || run.temp == nil || *run.temp > a.MaxTempC {
		return fail()
	}
	if _, err := verify(ctx, run.dev); err != nil {
		return append(report, db.ProvisionCheck{Key: "exit", Status: "fail"}), errors.New("не підтверджено вихідний IP і регіон")
	}
	return append(report, db.ProvisionCheck{Key: "exit", Status: "ok"}), nil
}
