package devices_test

import (
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The test binary copied as adb.exe becomes a phone. It is a separate process with its own state
// file, so the tests below cross the same two process borders as a real upload.
func TestMain(m *testing.M) {
	if name := strings.ToLower(filepath.Base(os.Args[0])); name == "adb.exe" || name == "adb" {
		os.Exit(adbMain(os.Args[1:]))
	}
	os.Exit(m.Run())
}

type phone struct {
	Screen, Caption, Audience, IME string
	Handle                         string // shown on the post form
	Focused                        bool
	Offline, Stubborn              bool // no connection, audience choice is ignored
	NoKeyboard                     bool
	Proxy                          string // global http_proxy
	LosesProxy                     bool   // the vendor ROM drops the setting
	Temperature                    int
	Injected                       []string // commands that escaped from an argument
	Posted                         string   // audience the post went out with
	Files                          []string
}

func phonePath() string {
	exe, _ := os.Executable()
	return filepath.Join(filepath.Dir(exe), "phone.json")
}

func readPhone(path string) (p phone, err error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(raw, &p)
	}
	return p, err
}

func (p phone) save(path string) {
	raw, _ := json.Marshal(p)
	_ = os.WriteFile(path, raw, 0o600)
}

const systemIME, adbIME = "com.google.android.inputmethod.latin/.LatinIME", "com.android.adbkeyboard/.AdbIME"

func adbMain(args []string) int {
	p, err := readPhone(phonePath())
	if err != nil || p.Offline {
		fmt.Fprintln(os.Stderr, "device offline")
		return 1
	}
	if len(args) > 1 && args[0] == "-s" {
		args = args[2:]
	}
	code := 0
	switch args[0] {
	case "push":
		p.Files = append(p.Files, args[2])
	case "exec-out":
		if args[1] == "screencap" {
			fmt.Print("\x89PNG fake")
		} else {
			fmt.Print(p.dump())
		}
	case "shell":
		code = p.shell(strings.Join(args[1:], " ")) // adb joins the arguments, sh parses them again
	}
	p.save(phonePath())
	return code
}

// words splits a line like sh. Anything after an unquoted separator would run as a new command.
func words(line string) (out []string, rest string) {
	var cur strings.Builder
	var quote rune
	started := false
	runes := []rune(line)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == '\\' && i+1 < len(runes):
			i++
			cur.WriteRune(runes[i])
			started = true
		case r == '#' && !started:
			return out, ""
		case strings.ContainsRune(";&|`$()<>", r):
			return out, string(runes[i:])
		case r == ' ':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if started {
		out = append(out, cur.String())
	}
	return out, ""
}

func (p *phone) shell(line string) int {
	w, rest := words(line)
	if rest != "" {
		p.Injected = append(p.Injected, rest)
		return 2
	}
	cmd := strings.Join(w, " ")
	switch {
	case cmd == "dumpsys battery":
		fmt.Printf("level: 80\ntemperature: %d\n", p.Temperature)
	case cmd == "dumpsys power":
		fmt.Println("mWakefulness=Awake")
	case cmd == "wm size":
		fmt.Println("Physical size: 1080x2400")
	case strings.HasPrefix(cmd, "am start"):
		p.Screen = "editor"
	case cmd == "ime list -a -s":
		fmt.Println(systemIME)
		if !p.NoKeyboard {
			fmt.Println(adbIME)
		}
	case strings.HasPrefix(cmd, "settings put global http_proxy "):
		if !p.LosesProxy {
			p.Proxy = w[4]
		}
	case cmd == "settings get global http_proxy":
		fmt.Println(p.Proxy)
	case cmd == "settings get secure default_input_method":
		fmt.Println(p.IME)
	case strings.HasPrefix(cmd, "ime set "):
		p.IME = w[2]
	case strings.HasPrefix(cmd, "am broadcast -a ADB_INPUT_B64"):
		if text, err := base64.StdEncoding.DecodeString(w[len(w)-1]); err == nil && p.IME == adbIME && p.Focused {
			p.Caption += string(text)
		}
		fmt.Println("Broadcast completed: result=0") // like the real ADBKeyboard
	case strings.HasPrefix(cmd, "cmd clipboard"):
		fmt.Println("No shell command implementation.")
	case strings.HasPrefix(cmd, "input text "):
		if p.Focused {
			p.Caption += strings.ReplaceAll(w[2], "%s", " ")
		}
	case strings.HasPrefix(cmd, "input tap "):
		p.tap(w[2] + "," + w[3])
	case strings.HasPrefix(cmd, "rm -f /sdcard/Movies/Farm/farm_"):
		p.Files = nil
	}
	return 0
}

func (p *phone) tap(at string) {
	switch p.Screen + "@" + at {
	case "editor@890,2170":
		p.Screen = "post"
	case "post@400,510":
		p.Focused = true
	case "post@510,940":
		p.Screen = "audience"
	case "audience@270,1075", "audience@270,1235":
		p.Screen = "post"
		if !p.Stubborn {
			p.Audience = map[string]string{"270,1075": "Everyone", "270,1235": "Only you"}[at]
		}
	case "post@270,2170":
		p.Screen, p.Posted = "draft", "draft"
	case "post@780,2170":
		p.Screen, p.Posted = "done", p.Audience
	}
}

func (p phone) dump() string {
	var b strings.Builder
	node := func(id, text, bounds string) {
		b.WriteString(`<node enabled="true" clickable="true" resource-id="` + id + `" text="`)
		_ = xml.EscapeText(&b, []byte(text))
		b.WriteString(`" bounds="` + bounds + `" />`)
	}
	b.WriteString(`<?xml version='1.0' encoding='UTF-8'?><hierarchy>`)
	switch p.Screen {
	case "editor":
		node("app:id/btn_next", "Next", "[760,2100][1020,2240]")
	case "post":
		if p.Handle != "" {
			node("app:id/owner", p.Handle, "[40,120][600,200]")
		}
		caption := p.Caption
		if caption == "" {
			caption = "Describe your post"
		}
		node("app:id/et_desc", caption, "[40,380][760,640]")
		node("app:id/privacy_btn", p.Audience+" can view this post", "[40,900][980,980]")
		node("app:id/btn_draft", "Drafts", "[80,2100][460,2240]")
		node("app:id/btn_post", "Post", "[560,2100][1000,2240]")
	case "audience":
		node("", "Everyone", "[40,1040][500,1110]")
		node("", "Only me", "[40,1200][500,1270]")
	case "draft":
		node("", "Saved to drafts", "[40,1040][500,1110]")
	case "done":
		node("", "Uploaded", "[40,1040][500,1110]")
	}
	return b.String() + "</hierarchy>"
}
