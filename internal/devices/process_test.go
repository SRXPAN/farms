package devices_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"farms/internal/config"
	"farms/internal/db"
	"farms/internal/devices"
	"farms/internal/orchestrator"
	"farms/migrations"
)

// Quotes, separators and a leading # would break or extend an unquoted shell command on the phone.
const (
	trickyCaption = `#Київ: "тихий" ринок; don't miss $(reboot) & більше`
	trickyASCII   = `#shorts: don't miss "Kyiv"; $(reboot) & 50% more`
)

type rig struct {
	t     *testing.T
	svc   devices.Service
	dev   db.AndroidDevice
	state string
	// commits holds the phone screen at the moment Go approved the upload.
	commits []phone
}

// newRig wires the real service, the real adapter process and a fake adb.exe process.
func newRig(t *testing.T, p phone) *rig {
	t.Helper()
	t.Parallel()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	adapter := filepath.Join(repo, "adapters", "publisher", "adb_android")
	python := filepath.Join(adapter, ".venv", "bin", "python")
	if runtime.GOOS == "windows" {
		python = filepath.Join(adapter, ".venv", "Scripts", "python.exe")
	}
	if _, err := os.Stat(python); err != nil {
		t.Skip("adb_android environment is not installed")
	}
	root := t.TempDir()
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) []byte {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var manifest map[string]any
	if err := json.Unmarshal(read(filepath.Join(adapter, "adapter.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["entry_command"] = []string{python, filepath.Join(adapter, "main.py")}
	raw, _ := json.Marshal(manifest)
	write(filepath.Join(root, "adapters", "publisher", "adb_android", "adapter.json"), raw)
	// Same steps and selectors, without the human pauses.
	profile := read(filepath.Join(repo, "config", "android_profiles", "tiktok_default.json"))
	profile = regexp.MustCompile(`"delay_ms": \[[^\]]*\]`).ReplaceAll(profile, []byte(`"delay_ms": []`))
	write(filepath.Join(root, "config", "android_profiles", "tiktok_default.json"), profile)
	write(filepath.Join(root, "temp", "video.mp4"), []byte("mp4"))

	adb := filepath.Join(root, "phone", "adb.exe")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(adb), 0o700); err != nil {
		t.Fatal(err)
	}
	in, err := os.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(adb, os.O_CREATE|os.O_WRONLY, 0o700)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if p.Audience == "" {
		p.Audience = "Everyone"
	}
	if p.Temperature == 0 {
		p.Temperature = 330
	}
	p.IME = systemIME
	r := &rig{t: t, state: filepath.Join(root, "phone", "phone.json")}
	p.save(r.state)

	ctx := context.Background()
	store, err := db.Open(filepath.Join(root, "data", "factory.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := store.MigrateFS(ctx, migrations.FS); err != nil {
		t.Fatal(err)
	}
	found, err := store.UpsertScannedDevices(ctx, []db.ScannedDevice{{Serial: "SER1", State: "device", Model: "Pixel"}}, time.Now())
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	r.dev = found[0]
	r.svc = devices.Service{Root: root, Store: store, Pools: orchestrator.NewPools(1, 2, 2),
		Config: config.Config{Extras: map[string]string{"ALLOW_EXPERIMENTAL_ADB": "true", "ADB_PATH": adb}}}
	return r
}

func (r *rig) bind(handles ...string) {
	r.t.Helper()
	ctx := context.Background()
	for i, handle := range handles {
		b, err := r.svc.Store.CreateBrand(ctx, db.Brand{Slug: "b" + string(rune('a'+i)), Name: handle, Niche: "n", Language: "uk-UA", MarketCountry: "UA", TargetTimezone: "UTC"}, time.Now())
		if err != nil {
			r.t.Fatal(err)
		}
		a, err := r.svc.Store.CreateAccount(ctx, db.PlatformAccount{BrandID: b.ID, Platform: "tiktok", Handle: handle}, time.Now())
		if err != nil {
			r.t.Fatal(err)
		}
		if err = r.svc.Store.ConfigurePublisher(ctx, a.ID, db.PublisherSettings{Mode: "adb_android", DeviceID: r.dev.ID, Visibility: "private"}); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *rig) publish(visibility, caption string) (devices.PublishOutcome, phone, error) {
	r.t.Helper()
	out, err := r.svc.Publish(context.Background(), devices.PublishRequest{
		PublicationID: "pub_1", AccountID: "acc_1", AccountHandle: "@mob", DeviceID: r.dev.ID, Platform: "tiktok",
		AppPackage: "com.zhiliaoapp.musically", Visibility: visibility, VideoPath: filepath.Join(r.svc.Root, "temp", "video.mp4"),
		Title: "Hook", Description: caption,
		Commit: func(context.Context) error {
			p, err := readPhone(r.state)
			r.commits = append(r.commits, p)
			time.Sleep(300 * time.Millisecond) // SQLite is slower than the event pipe
			return err
		},
	})
	p, pErr := readPhone(r.state)
	if pErr != nil {
		r.t.Fatal(pErr)
	}
	if len(p.Injected) > 0 {
		r.t.Fatalf("caption escaped into the phone shell: %q", p.Injected)
	}
	if p.IME != systemIME {
		r.t.Fatalf("keyboard of the phone was not restored: %s", p.IME)
	}
	return out, p, err
}

func TestProcessPublishWaitsForCommitAndNeverGuessesTheResult(t *testing.T) {
	r := newRig(t, phone{Handle: "@mob"})
	r.bind("@mob", "@second")
	out, p, err := r.publish("private", trickyCaption)
	if err == nil || out.State != "ACTION_REQUIRED" || !strings.Contains(out.Reason, "URL") || out.Link != "" {
		t.Fatalf("a post without URL must wait for the operator: %+v %v", out, err)
	}
	if p.Posted != "Only you" || p.Caption != trickyCaption {
		t.Fatalf("wrong post: audience %q, caption %q", p.Posted, p.Caption)
	}
	if len(r.commits) != 1 || r.commits[0].Posted != "" || r.commits[0].Screen != "post" {
		t.Fatalf("commit must precede the final tap: %+v", r.commits)
	}
	if len(p.Files) != 0 || out.Screenshot == "" {
		t.Fatalf("expected a screenshot and a clean phone: %+v %+v", out, p.Files)
	}
}

func TestProcessDraft(t *testing.T) {
	r := newRig(t, phone{})
	out, p, err := r.publish("draft", trickyASCII)
	if err != nil || out.State != "DRAFT_UPLOADED" || p.Posted != "draft" || len(r.commits) != 1 || p.Caption != trickyASCII {
		t.Fatalf("draft: %+v %+v %v", out, p, err)
	}
}

func TestProcessStopsBeforeCommit(t *testing.T) {
	for name, c := range map[string]struct {
		phone  phone
		second bool
		want   string
	}{
		"audience did not change":  {phone: phone{Handle: "@mob", Stubborn: true}, want: "Аудиторію"},
		"text was not typed":       {phone: phone{Handle: "@mob", NoKeyboard: true}, want: "UTF-8"},
		"profile is not confirmed": {phone: phone{}, second: true, want: "профіль не підтверджено"},
		"another profile is open":  {phone: phone{Handle: "@second"}, second: true, want: "@mob"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, c.phone)
			if c.second {
				r.bind("@mob", "@second")
			}
			out, p, err := r.publish("private", trickyCaption)
			if err == nil || out.State != "ACTION_REQUIRED" || !strings.Contains(out.Reason, c.want) {
				t.Fatalf("want %q, got %+v %v", c.want, out, err)
			}
			if len(r.commits) != 0 || p.Posted != "" {
				t.Fatalf("nothing may be sent: commits %d, posted %q", len(r.commits), p.Posted)
			}
		})
	}
}

func TestProcessUnsentSlotIsDeferred(t *testing.T) {
	for name, c := range map[string]struct {
		phone  phone
		status string
	}{
		"overheated":   {phone{Temperature: 470}, "ONLINE"},
		"disconnected": {phone{Offline: true}, "OFFLINE"},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, c.phone)
			out, _, err := r.publish("private", trickyCaption)
			if err == nil || out.State != "DEFERRED" || out.RetryAfter <= 0 || len(r.commits) != 0 {
				t.Fatalf("expected a later attempt: %+v %v", out, err)
			}
			dev, dErr := r.svc.Store.GetDevice(context.Background(), r.dev.ID)
			if dErr != nil || dev.Status != c.status {
				t.Fatalf("device status %s, want %s (%v)", dev.Status, c.status, dErr)
			}
		})
	}
}

func TestProcessRefusedCommit(t *testing.T) {
	r := newRig(t, phone{Handle: "@mob"})
	out, err := r.svc.Publish(context.Background(), devices.PublishRequest{
		PublicationID: "pub_1", AccountHandle: "@mob", DeviceID: r.dev.ID, Platform: "tiktok", AppPackage: "com.zhiliaoapp.musically",
		Visibility: "public", VideoPath: filepath.Join(r.svc.Root, "temp", "video.mp4"), Description: "ok",
		Commit: func(context.Context) error { return errors.New("window closed") },
	})
	p, pErr := readPhone(r.state)
	if err == nil || pErr != nil || out.State != "ACTION_REQUIRED" || p.Posted != "" {
		t.Fatalf("refused commit must stop the upload: %+v %+v %v", out, p, err)
	}
}
