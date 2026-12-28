package components

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// shop serves files the way a publisher does and can break a transfer.
type shop struct {
	*httptest.Server
	files map[string][]byte
	cut   atomic.Int64 // bytes of one answer before the line breaks, 0 sends everything
	asked atomic.Int64
	whole atomic.Bool // a server without Range
	spoil atomic.Bool
}

func newShop(t *testing.T) *shop {
	s := &shop{files: map[string][]byte{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.asked.Add(1)
		body, ok := s.files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if s.spoil.Load() {
			body = bytes.Repeat([]byte("x"), len(body))
		}
		if s.whole.Load() {
			r.Header.Del("Range")
		}
		if n := s.cut.Load(); n > 0 {
			w = &cutter{ResponseWriter: w, left: n}
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(s.Close)
	return s
}

type cutter struct {
	http.ResponseWriter
	left int64
}

func (c *cutter) Write(p []byte) (int, error) {
	if c.left <= 0 {
		panic(http.ErrAbortHandler)
	}
	n, err := c.ResponseWriter.Write(p[:min(int64(len(p)), c.left)])
	c.left -= int64(n)
	if err == nil && n < len(p) {
		c.ResponseWriter.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	return n, err
}

func (s *shop) put(name string, body []byte) File {
	s.files["/"+name] = body
	sum := sha256.Sum256(body)
	return File{URL: s.URL + "/" + name, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
}

func zipped(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, text := range entries {
		w, err := z.Create(name)
		if err == nil {
			_, err = w.Write([]byte(text))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testManager(t *testing.T, root string, parts ...Component) *Manager {
	t.Helper()
	m := newManager(root, Catalog{SchemaVersion: 1, Components: parts})
	m.loader.pause = func(int) time.Duration { return time.Millisecond }
	m.after = func() {}
	return m
}

func tool(s *shop, t *testing.T, version, text string) Component {
	f := s.put("tool-"+version+".zip", zipped(t, map[string]string{"pkg/bin/tool.exe": text, "pkg/doc.txt": "x"}))
	f.Pick = map[string]string{"pkg/bin/tool.exe": "tool.exe"}
	return Component{ID: "tool", Title: "Tool", Kind: KindArchive, Version: version, Target: "tools/tool", Required: true, UnpackedBytes: 10, Files: []File{f}}
}

func voice(s *shop, size int) Component {
	f := s.put("v.onnx", bytes.Repeat([]byte("voice567"), size/8))
	f.Name = "v.onnx"
	return Component{ID: "voice", Title: "Voice", Kind: KindFiles, Version: "1", Target: "tools/models/piper", Language: "uk-UA", UnpackedBytes: int64(size), Files: []File{f}}
}

func do(t *testing.T, m *Manager, repair bool, ids ...string) Job {
	t.Helper()
	if err := m.Start(ids, repair); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	return m.Status()
}
