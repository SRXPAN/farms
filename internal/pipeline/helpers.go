package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"farms/internal/db"
)

func (e *Engine) loadSourceMap(ctx context.Context) map[string]db.Source {
	list, err := e.Store.ListSources(ctx)
	if err != nil {
		return nil
	}
	m := make(map[string]db.Source, len(list))
	for _, s := range list {
		m[s.ID] = s
	}
	return m
}

func (e *Engine) sliceTranscriptText(clip db.SourceClip) string {
	var tx transcriptFile
	if ok, _ := e.Cache.LoadTranscript(clip.SourceID, &tx, nil); !ok {
		return ""
	}
	var parts []string
	for _, seg := range tx.Segments {
		if seg.EndMs < clip.StartMs || seg.StartMs > clip.EndMs {
			continue
		}
		if t := strings.TrimSpace(seg.Text); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

func formatExcludedRanges(clips []db.SourceClip) string {
	if len(clips) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(clips))
	for _, c := range clips {
		parts = append(parts, fmt.Sprintf("[%d..%d ms]", c.StartMs, c.EndMs))
	}
	return strings.Join(parts, ", ")
}

func formatTranscriptLines(tx transcriptFile) string {
	var b strings.Builder
	for _, s := range tx.Segments {
		fmt.Fprintf(&b, "[%d-%d ms] %s\n", s.StartMs, s.EndMs, strings.TrimSpace(s.Text))
	}
	return b.String()
}

func strVal(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	v, _ := m[k].(string)
	return strings.TrimSpace(v)
}

func floatVal(m map[string]any, k string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[k].(type) {
	case float64:
		return v
	case json.Number:
		f, _ := v.Float64()
		return f
	default:
		return 0
	}
}

func intVal(m map[string]any, k string) int {
	return int(floatVal(m, k))
}

// errWithReason joins an adapter error with the adapter's reason without repeating identical text
// (the runner reports "перевищено тайм-аут адаптера (watchdog)" both as error and as reason).
func errWithReason(prefix string, err error, reason string) error {
	reason = strings.TrimSpace(reason)
	// Some wrappers already add parentheses around the runner detail.
	if strings.HasPrefix(reason, "(") && strings.HasSuffix(reason, ")") && strings.Contains(err.Error(), reason[1:len(reason)-1]) {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	if reason == "" || strings.Contains(err.Error(), reason) {
		return fmt.Errorf("%s: %w", prefix, err)
	}
	return fmt.Errorf("%s: %w (%s)", prefix, err, reason)
}
