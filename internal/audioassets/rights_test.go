package audioassets

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExplicitCommercialGrants(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "data", "assets")
	for _, kind := range []string{"music", "sfx"} {
		if err := os.MkdirAll(filepath.Join(dir, kind), 0700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("music/file.wav", "fixture")
	write("sfx/file.wav", "fixture")
	if u, err := Choose(root, "v", []string{"music", "sfx"}); err != nil || len(u) != 0 {
		t.Fatal(u, err)
	}
	grant := fmt.Sprintf(`[{"file":"music/file.wav","sha256":"%x","commercial_sync_and_distribution":true},
 {"file":"sfx/file.wav","sha256":"%x","commercial_sync_and_distribution":false}]`, sha256.Sum256([]byte("fixture")), sha256.Sum256([]byte("fixture")))
	write("rights.json", grant)
	u, err := Choose(root, "v", []string{"music", "sfx"})
	if err != nil || len(u) != 1 || u[0].Kind != "music" {
		t.Fatal(u, err)
	}
	m, _ := json.Marshal(map[string]any{"audio_assets": u})
	if strings.Contains(string(m), "file.wav") || Check(root, string(m), "youtube") != nil {
		t.Fatal(string(m))
	}
	write("music/file.wav", "changed")
	if u, err := Choose(root, "v", []string{"music", "sfx"}); err == nil || len(u) != 0 || Check(root, string(m), "youtube") == nil {
		t.Fatal("unapproved replacement", u, err)
	}
	write("music/file.wav", "fixture")
	write("rights.json", "[]")
	if Check(root, string(m), "youtube") == nil {
		t.Fatal("revocation ignored")
	}
	write("rights.json", strings.Replace(grant, "music/", "music/../sfx/", 1))
	if u, _ := Choose(root, "v", []string{"music", "sfx"}); len(u) > 0 {
		t.Fatal("traversal")
	}
}
