package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"farms/internal/components"
)

// The voices are taken from one revision, a later change of the repository does not reach the buyer.
const piper = "https://huggingface.co/rhasspy/piper-voices/resolve/97f2183611472245675bc257b5849a85ad0e853e/"

// pin turns the written list into the exact one. A SHA-256 named in the source is compared, a missing one is taken from
// the file that arrives, so the first pin of a new file has to be compared with its publisher by a person.
func pin(root string) error {
	raw, err := os.ReadFile(filepath.Join(root, "cmd", "release", "components.json"))
	if err != nil {
		return err
	}
	var c components.Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return err
	}
	cache := filepath.Join(root, ".cache", "release")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return err
	}
	seen := map[string]binaries{}
	for i := range c.Components {
		x := &c.Components[i]
		var own binaries
		if err := expand(root, x); err != nil {
			return fmt.Errorf("%s: %w", x.ID, err)
		}
		for n := range x.Files {
			f := &x.Files[n]
			name, err := download(cache, f)
			if err != nil {
				return fmt.Errorf("%s: %s: %w", x.ID, f.URL, err)
			}
			if x.Kind == components.KindFiles {
				x.UnpackedBytes += f.Size
				continue
			}
			err = each(name, *f, func(entry string, size int64, r io.Reader) error {
				x.UnpackedBytes += size
				return own.scan(entry, r)
			})
			if err != nil {
				return fmt.Errorf("%s: %s: %w", x.ID, f.URL, err)
			}
		}
		seen[x.ID] = own
		var from []binaries
		for _, need := range x.Needs {
			from = append(from, seen[need])
		}
		if lost := own.missing(from...); len(lost) > 0 {
			return fmt.Errorf("%s: на чистій Windows не запуститься, бракує %s", x.ID, strings.Join(lost, ", "))
		}
		if x.Kind == components.KindPythonEnv { // Python keeps compiled copies next to the sources
			x.UnpackedBytes += x.UnpackedBytes / 4
		}
		fmt.Printf("%-12s %7.1f МБ завантажити, %7.1f МБ на диску\n", x.ID, float64(x.DownloadBytes())/1e6, float64(x.UnpackedBytes)/1e6)
	}
	out, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if _, err := components.Parse(out); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, filepath.FromSlash(components.CatalogPath)), out, 0o644)
}

// expand names the files a line of the source stands for: the wheels of an adapter, the three files of a Piper voice.
func expand(root string, x *components.Component) error {
	if x.Kind == components.KindPythonEnv {
		lock, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path.Dir(x.Target)), "uv.lock"))
		if err != nil {
			return err
		}
		x.LockSHA256 = components.HashLock(lock)
		x.Files, err = components.Wheels(lock)
		return err
	}
	var files []components.File
	for _, f := range x.Files {
		base, ok := strings.CutPrefix(f.URL, "@piper/")
		if !ok {
			files = append(files, f)
			continue
		}
		name := path.Base(base)
		files = append(files,
			components.File{URL: piper + path.Dir(base) + "/MODEL_CARD", Name: name + ".MODEL_CARD"},
			components.File{URL: piper + base + ".onnx.json", Name: name + ".onnx.json"},
			components.File{URL: piper + base + ".onnx", Name: name + ".onnx"})
	}
	x.Files = files
	return nil
}

func download(cache string, f *components.File) (string, error) {
	sum := sha256.Sum256([]byte(f.URL))
	name := filepath.Join(cache, hex.EncodeToString(sum[:8]))
	if _, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
		resp, err := http.Get(f.URL)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", errors.New(resp.Status)
		}
		out, err := os.Create(name + ".part")
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, resp.Body)
		if err = errors.Join(err, out.Close()); err != nil {
			return "", err
		}
		if err := os.Rename(name+".part", name); err != nil {
			return "", err
		}
	}
	in, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer in.Close()
	h := sha256.New()
	n, err := io.Copy(h, in)
	if err != nil {
		return "", err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if f.SHA256 != "" && f.SHA256 != got || f.Size != 0 && f.Size != n {
		return "", fmt.Errorf("отримано інший файл: SHA-256 %s, %d Б", got, n)
	}
	f.SHA256, f.Size = got, n
	return name, nil
}
