package audioassets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGrantsLimitPlatformsAndKeepForeignEntries(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "data", "assets")
	put := func(name, text string) {
		t.Helper()
		p := filepath.Join(base, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("music/a.mp3", "a")
	put("rights.json", `[{"file":"music/old.mp3","sha256":"`+strings.Repeat("a", 64)+`","commercial_sync_and_distribution":true,"note":"mine"}]`)
	now := time.Unix(1, 0)
	if err := SaveGrant(root, "music", "a.mp3", Grant{License: "unknown"}, now); err == nil {
		t.Fatal("unknown licence accepted")
	}
	// The platform limit comes from the licence, never from the caller.
	if err := SaveGrant(root, "music", "a.mp3", Grant{License: "youtube_audio_library", Platforms: []string{"tiktok"}}, now); err != nil {
		t.Fatal(err)
	}
	if err := SaveGrant(root, "music", "missing.mp3", Grant{License: "own"}, now); err == nil {
		t.Fatal("grant without a file")
	}
	if got := Grants(root, "music")["a.mp3"]; got.License != "youtube_audio_library" || len(got.Platforms) != 1 {
		t.Fatal(got)
	}
	if uses, _ := Choose(root, "v", []string{"music"}, "youtube", "tiktok"); len(uses) != 0 {
		t.Fatal("a YouTube-only track chosen for TikTok")
	}
	uses, _ := Choose(root, "v", []string{"music"}, "youtube") // it also warns about the missing old.mp3
	if len(uses) != 1 {
		t.Fatal(uses)
	}
	m, _ := json.Marshal(map[string]any{"audio_assets": uses})
	if Check(root, string(m), "youtube") != nil || Check(root, string(m), "tiktok") == nil {
		t.Fatal("delivery must follow the licence")
	}
	if err := DropGrant(root, "music", "a.mp3"); err != nil || len(Grants(root, "music")) != 0 {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(base, "rights.json"))
	if !strings.Contains(string(raw), `"note": "mine"`) {
		t.Fatal("a foreign entry was changed", string(raw))
	}
	put("rights.json", "{broken")
	if err := SaveGrant(root, "music", "a.mp3", Grant{License: "own"}, now); err == nil {
		t.Fatal("a damaged catalog was overwritten")
	}
}
