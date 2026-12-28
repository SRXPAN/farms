package components

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnArchiveCannotLeaveItsFolder(t *testing.T) {
	for _, name := range []string{"../evil.exe", "pkg/../../evil.exe", "C:/evil.exe", "/evil.exe"} {
		archive := filepath.Join(t.TempDir(), "a.zip")
		if err := os.WriteFile(archive, zipped(t, map[string]string{name: "x"}), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := unpack(archive, t.TempDir(), func(n string) string { return n }); err == nil {
			t.Error(name)
		}
	}
}

func TestOnlyASignedListIsRead(t *testing.T) {
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key, root := base64.StdEncoding.EncodeToString(public), t.TempDir()
	raw, _ := json.Marshal(Catalog{SchemaVersion: 1})
	raw = append(raw, '\n')
	put := func(name string, body []byte) {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(full), 0o755), os.WriteFile(full, body, 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	put(CatalogPath, raw)
	if _, err := loadSigned(root, key); !errors.Is(err, ErrUntrusted) {
		t.Fatal("no signature:", err)
	}
	put(SignaturePath, []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(private, raw))))
	put(CatalogPath, bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n")))
	if _, err := loadSigned(root, key); err != nil {
		t.Fatal("line ends of Git:", err)
	}
	if _, err := loadSigned(root, publicKey); !errors.Is(err, ErrUntrusted) {
		t.Fatal("another key:", err)
	}
	put(CatalogPath, []byte(strings.Replace(string(raw), `"platform":""`, `"platform":"x"`, 1)))
	if _, err := loadSigned(root, key); !errors.Is(err, ErrUntrusted) {
		t.Fatal("a changed list:", err)
	}
}

func TestAListMayNotNameTheDataOfTheBuyer(t *testing.T) {
	good := Component{ID: "a", Kind: KindFiles, Target: "tools/a", License: "MIT", LicenseURL: "u", SourceURL: "u", UnpackedBytes: 1,
		Files: []File{{URL: "https://example.com/a", SHA256: strings.Repeat("0", 64), Size: 1, Name: "a"}}}
	if err := good.validate(map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Component){
		"data":       func(c *Component) { c.Target = "data/profiles" },
		"up":         func(c *Component) { c.Target = "tools/../data" },
		"state":      func(c *Component) { c.Target = "tools/.components/x" },
		"adapter":    func(c *Component) { c.Target = "adapters/mutator/tts" },
		"http":       func(c *Component) { c.Files[0].URL = "http://example.com/a" },
		"name":       func(c *Component) { c.Files[0].Name = "../a" },
		"no hash":    func(c *Component) { c.Files[0].SHA256 = "" },
		"no licence": func(c *Component) { c.License = "" },
		"order":      func(c *Component) { c.Needs = []string{"later"} },
	} {
		c := good
		c.Files = append([]File(nil), good.Files...)
		change(&c)
		if c.validate(map[string]bool{}) == nil {
			t.Error(name)
		}
	}
	if _, err := Parse([]byte(fmt.Sprintf(`{"schema_version":%d}`, SchemaVersion+1))); err == nil || !strings.Contains(err.Error(), "Оновіть програму") {
		t.Fatal(err)
	}
}

func TestCompiledCopiesStayWithPython(t *testing.T) {
	archive, dst := filepath.Join(t.TempDir(), "a.whl"), t.TempDir()
	if err := os.WriteFile(archive, zipped(t, map[string]string{"pkg/a.py": "x", "pkg/__pycache__/a.pyc": "old", "pkg-1.data/purelib/b.py": "y", "pkg-1.data/scripts/run.py": "z"}), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := unpack(archive, dst, wheelPlace)
	if err != nil || len(got) != 2 || text(dst, sitePackages+"/pkg/a.py") != "x" || text(dst, sitePackages+"/b.py") != "y" {
		t.Fatalf("%+v %v", got, err)
	}
}
