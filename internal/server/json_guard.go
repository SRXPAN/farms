package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"farms/internal/events"
)

type guardedJSON struct {
	http.ResponseWriter
	redactor *events.Redactor
}

func (s *Server) jsonGuard(w http.ResponseWriter) *guardedJSON {
	cfg, _ := s.loadConfig()
	return &guardedJSON{w, events.NewRedactor(cfg.SecretValues()...)}
}

// Redact individual decoded strings, never the serialized document (escaping and JSON types matter).
func (g *guardedJSON) clean(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var tree any
	if dec.Decode(&tree) != nil {
		return nil
	}
	return g.scrub(tree)
}

func (g *guardedJSON) scrub(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, item := range x {
			x[k] = g.scrub(item)
		}
	case []any:
		for i, item := range x {
			x[i] = g.scrub(item)
		}
	case string:
		if strings.HasPrefix(x, "https://") || strings.HasPrefix(x, "http://") {
			if u, err := url.Parse(x); err == nil {
				u.User = nil
				q := u.Query()
				for key := range q {
					k := strings.ToLower(key)
					if strings.Contains(k, "token") || strings.Contains(k, "key") || strings.Contains(k, "secret") || strings.Contains(k, "signature") || strings.Contains(k, "password") {
						q.Del(key)
					}
				}
				u.RawQuery = q.Encode()
				x = u.String()
			}
		}
		return g.redactor.Redact(x)
	}
	return v
}
