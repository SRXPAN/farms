package toolchain

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAWeakPCIsToldAboutAndNotRefused(t *testing.T) {
	level := func(pc PC) string {
		var out []string
		for _, r := range pc.Judge() {
			if r.Level != "ok" {
				out = append(out, r.Key+":"+r.Level)
			}
			if r.Level != "ok" && r.Note == "" {
				t.Errorf("%s: немає пояснення", r.Key)
			}
		}
		return strings.Join(out, " ")
	}
	good := PC{Windows: "Windows 10", Build: 19045, Arch: "amd64", CPU: "x", Threads: 4, RAM: 8<<30 - 200<<20, Free: 30 << 30}
	if got := level(good); got != "" {
		t.Error("мінімальний ПК:", got)
	}
	weak := PC{Windows: "Windows 10", Build: 17763, Arch: "amd64", CPU: "x", Threads: 2, RAM: 4 << 30, Free: 5 << 30}
	if got := level(weak); got != "system:warn cpu:warn ram:warn disk:warn" {
		t.Error("слабкий ПК:", got)
	}
	good.Arch = "arm64"
	if got := level(good); got != "system:bad" {
		t.Error("чужа архітектура:", got)
	}
}

// A listed encoder is no proof: the driver is missing, the file is empty or the program hangs.
func TestOnlyAPlayedFileProvesAnEncoder(t *testing.T) {
	const played = "1080,1920,30"
	cases := map[string]struct {
		encode, probe string
		err           error
		ok            bool
		reason        string
	}{
		"працює":           {probe: played, ok: true},
		"немає драйвера":   {encode: "DLL amfrt64.dll failed to open", err: errors.New("exit status 1"), reason: "немає драйвера"},
		"порожній файл":    {probe: "1080,1920,0", reason: "не відтворюється"},
		"невідомий кодер":  {encode: "Unknown encoder 'h264_amf'", err: errors.New("exit status 1"), reason: "немає у FFmpeg"},
		"відмова розміру":  {encode: "Invalid argument", err: errors.New("exit status 1"), reason: "не прийняла"},
		"половина кадрів":  {probe: "1080,1920,12", reason: "не відтворюється"},
		"зайва кома в csv": {probe: played + ",", ok: true},
	}
	for name, c := range cases {
		deps := ProbeDeps{LookPath: func(s string) (string, error) { return s, nil }, Run: func(_ context.Context, name string, args ...string) (string, error) {
			if name == "ffprobe" {
				return c.probe, nil
			}
			if strings.Contains(strings.Join(args, " "), "libx264") {
				return "", nil
			}
			return c.encode, c.err
		}}
		dir := t.TempDir()
		got := TryEncoders(context.Background(), []GPU{{Name: "AMD Radeon RX 6600 XT"}, {Name: "AMD Radeon Graphics"}}, dir, deps)
		if len(got) != 2 || got[0].Encoder != "h264_amf" || got[1].Encoder != "libx264" {
			t.Fatal(name, got)
		}
		if got[0].OK != c.ok || !strings.Contains(got[0].Reason, c.reason) {
			t.Errorf("%s: %+v", name, got[0])
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: лишилися файли %v", name, left)
		}
	}
	none := TryEncoders(context.Background(), nil, t.TempDir(), ProbeDeps{LookPath: func(string) (string, error) { return "", errors.New("no") }})
	if len(none) != 1 || none[0].OK || !strings.Contains(none[0].Reason, "ще не встановлено") {
		t.Error(none)
	}
}
