package events

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxLogBytes = 10 * 1024 * 1024
	defaultMaxBackups  = 7
	defaultLogMaxAge   = 7 * 24 * time.Hour
)

type rotatingWriter struct {
	mu         sync.Mutex
	path       string
	maxBytes   int64
	maxBackups int
	maxAge     time.Duration
	file       *os.File
	size       int64
	extra      io.Writer
}

func openRotatingWriter(logPath string, maxBytes int64, extra io.Writer) (*rotatingWriter, error) {
	if maxBytes <= 0 {
		maxBytes = defaultMaxLogBytes
	}
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return nil, fmt.Errorf("створення директорії логів: %w", err)
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("відкриття лог-файлу %s: %w", logPath, err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &rotatingWriter{
		path:       logPath,
		maxBytes:   maxBytes,
		maxBackups: defaultMaxBackups,
		maxAge:     defaultLogMaxAge,
		file:       f,
		size:       info.Size(),
		extra:      extra,
	}, nil
}

func (w *rotatingWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.file != nil && w.size+int64(len(p)) > w.maxBytes {
		if err := w.rotateLocked(); err != nil {
			return 0, err
		}
	}
	if w.file != nil {
		n, err := w.file.Write(p)
		w.size += int64(n)
		if err != nil {
			return n, err
		}
	}
	if w.extra != nil {
		if _, err := w.extra.Write(p); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

func (w *rotatingWriter) rotateLocked() error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	oldest := fmt.Sprintf("%s.%d", w.path, w.maxBackups)
	_ = os.Remove(oldest)

	for i := w.maxBackups - 1; i >= 1; i-- {
		src := fmt.Sprintf("%s.%d", w.path, i)
		dst := fmt.Sprintf("%s.%d", w.path, i+1)
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, dst)
		}
	}
	if _, err := os.Stat(w.path); err == nil {
		if err := os.Rename(w.path, w.path+".1"); err != nil {
			return err
		}
	}

	cutoff := time.Now().Add(-w.maxAge)
	for i := 1; i <= w.maxBackups; i++ {
		p := fmt.Sprintf("%s.%d", w.path, i)
		if info, err := os.Stat(p); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(p)
		}
	}

	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	w.file = f
	w.size = 0
	return nil
}

func (w *rotatingWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	return err
}

type redactingHandler struct {
	inner    slog.Handler
	redactor *Redactor
}

func (h *redactingHandler) Enabled(ctx context.Context, lvl slog.Level) bool {
	return h.inner.Enabled(ctx, lvl)
}

func (h *redactingHandler) Handle(ctx context.Context, r slog.Record) error {
	clone := slog.NewRecord(r.Time, r.Level, h.redactor.Redact(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clone.AddAttrs(h.redactAttr(a))
		return true
	})
	return h.inner.Handle(ctx, clone)
}

func (h *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		redacted[i] = h.redactAttr(a)
	}
	return &redactingHandler{inner: h.inner.WithAttrs(redacted), redactor: h.redactor}
}

func (h *redactingHandler) WithGroup(name string) slog.Handler {
	return &redactingHandler{inner: h.inner.WithGroup(name), redactor: h.redactor}
}

func (h *redactingHandler) redactAttr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, h.redactor.Redact(v.String()))
	case slog.KindGroup:
		group := v.Group()
		out := make([]slog.Attr, len(group))
		for i, ga := range group {
			out[i] = h.redactAttr(ga)
		}
		return slog.Group(a.Key, anySlice(out)...)
	case slog.KindAny:
		switch val := v.Any().(type) {
		case error:
			return slog.String(a.Key, h.redactor.Redact(val.Error()))
		case fmt.Stringer:
			return slog.String(a.Key, h.redactor.Redact(val.String()))
		}
	}
	return slog.Attr{Key: a.Key, Value: v}
}

func anySlice(attrs []slog.Attr) []any {
	out := make([]any, len(attrs))
	for i, a := range attrs {
		out[i] = a
	}
	return out
}

// NewLogger creates a rotating (10 MB, 7 backups, 7-day age) redacting slog.Logger.
func NewLogger(logPath string, redactor *Redactor, extra io.Writer) (*slog.Logger, io.Closer, error) {
	return newRotatingLogger(logPath, defaultMaxLogBytes, redactor, extra)
}

func newRotatingLogger(logPath string, maxBytes int64, redactor *Redactor, extra io.Writer) (*slog.Logger, io.Closer, error) {
	rw, err := openRotatingWriter(logPath, maxBytes, extra)
	if err != nil {
		return nil, nil, err
	}
	if redactor == nil {
		redactor = NewRedactor()
	}
	base := slog.NewTextHandler(rw, &slog.HandlerOptions{Level: slog.LevelInfo})
	return slog.New(&redactingHandler{inner: base, redactor: redactor}), rw, nil
}

// WithContextFields binds job_id and brand_id fields to logger when non-empty.
func WithContextFields(l *slog.Logger, jobID, brandID string) *slog.Logger {
	if l == nil {
		return slog.Default()
	}
	var args []any
	if strings.TrimSpace(jobID) != "" {
		args = append(args, "job_id", jobID)
	}
	if strings.TrimSpace(brandID) != "" {
		args = append(args, "brand_id", brandID)
	}
	if len(args) == 0 {
		return l
	}
	return l.With(args...)
}
