package llm

import (
	"regexp"
	"strings"
)

var thinkBlockRe = regexp.MustCompile(`(?is)<think>.*?</think>`)

// cleanModelJSON prepares a model reply for json.Unmarshal: it removes reasoning blocks
// (<think>…</think>, emitted by Qwen3.x in thinking mode — including the form where the chat
// template opened <think> and only the closing tag appears), markdown fences (```json … ```)
// and any prose around the outermost JSON object/array.
func cleanModelJSON(raw string) string {
	s := thinkBlockRe.ReplaceAllString(raw, "")
	if i := strings.LastIndex(strings.ToLower(s), "</think>"); i >= 0 {
		s = s[i+len("</think>"):]
	}
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "```"); i >= 0 {
		rest := s[i+3:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 && !strings.ContainsAny(rest[:nl], "{[") {
			rest = rest[nl+1:] // skip the language tag line (```json)
		} else {
			rest = strings.TrimPrefix(strings.TrimPrefix(rest, "json"), "JSON")
		}
		if j := strings.Index(rest, "```"); j >= 0 {
			rest = rest[:j]
		}
		s = strings.TrimSpace(rest)
	}
	return extractJSONValue(s)
}

// extractJSONValue trims prose before the first '{' / '[' and after its last matching closer.
func extractJSONValue(s string) string {
	start := strings.IndexAny(s, "{[")
	if start < 0 {
		return s
	}
	closer := byte('}')
	if s[start] == '[' {
		closer = ']'
	}
	end := strings.LastIndexByte(s, closer)
	if end < start {
		return s[start:]
	}
	return s[start : end+1]
}
