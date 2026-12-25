package db

import (
	"context"
	"encoding/json"
	"errors"
)

// VideoPassport is the provenance of one finished video (OSS #7): every shot with its scene, page
// and clone origin, the script model, the voice, the audio grants and the QC verdict. It answers
// «where does each frame come from» from the Outbox package alone.
type VideoPassport struct {
	VariantID   string           `json:"variant_id"`
	BrandID     string           `json:"brand_id"`
	TopicID     string           `json:"topic_id,omitempty"`
	TopicQuery  string           `json:"topic_query,omitempty"`
	FactSources []string         `json:"fact_sources"`
	ScriptModel string           `json:"script_model"`
	LLMCost     string           `json:"llm_cost"`
	Voice       string           `json:"voice"`
	TTSEngine   string           `json:"tts_engine"`
	Encoder     string           `json:"encoder"`
	Shots       []PassportShot   `json:"shots"`
	Audio       []map[string]any `json:"audio_assets"`
	QCStatus    string           `json:"qc_status"`
	QCChecks    []map[string]any `json:"qc_checks"`
}

// PassportShot is one cut of the montage and where its footage came from.
type PassportShot struct {
	ShotID      string `json:"shot_id"`
	Scene       int    `json:"scene"`
	StartMs     int64  `json:"start_ms"`
	EndMs       int64  `json:"end_ms"`
	SourceURL   string `json:"source_url"`
	SourceTitle string `json:"source_title"`
	FilePath    string `json:"-"`
	SHA256      string `json:"sha256,omitempty"` // filled by the exporter from the file itself
	CloneOf     string `json:"clone_of,omitempty"`
	Missing     bool   `json:"missing,omitempty"`
}

// BuildVideoPassport reads the passport of a variant; shot file hashes are added by the caller.
func (s *Store) BuildVideoPassport(ctx context.Context, variantID string) (VideoPassport, error) {
	p := VideoPassport{VariantID: variantID, FactSources: []string{}, Shots: []PassportShot{}, Audio: []map[string]any{},
		QCChecks: []map[string]any{}, LLMCost: "невідома: витрати LLM обліковуються по каналах, не по ролику"}
	var manifest, script, report string
	err := s.reader.QueryRowContext(ctx, `SELECT v.brand_id, coalesce(v.render_manifest,'{}'), coalesce(v.script_json,'{}'),
 coalesce(v.qc_status,''), coalesce(v.qc_report,'{}') FROM variants v WHERE v.id=?`, variantID).
		Scan(&p.BrandID, &manifest, &script, &p.QCStatus, &report)
	if err != nil {
		return p, err
	}
	var m struct {
		Model   string           `json:"script_model"`
		Voice   string           `json:"voice"`
		Engine  string           `json:"tts_engine"`
		Encoder string           `json:"encoder"`
		Audio   []map[string]any `json:"audio_assets"`
		Cuts    []struct {
			Shot  string `json:"shot_id"`
			Scene int    `json:"scene"`
			Start int64  `json:"start_ms"`
			End   int64  `json:"end_ms"`
		} `json:"cuts"`
	}
	if json.Unmarshal([]byte(manifest), &m) != nil {
		return p, errors.New("пошкоджено маніфест монтажу")
	}
	p.ScriptModel, p.Voice, p.TTSEngine, p.Encoder = m.Model, m.Voice, m.Engine, m.Encoder
	if m.Audio != nil {
		p.Audio = m.Audio
	}
	var sb struct {
		TopicID string `json:"topic_id"`
	}
	_ = json.Unmarshal([]byte(script), &sb)
	p.TopicID = sb.TopicID
	if p.TopicID != "" {
		_ = s.reader.QueryRowContext(ctx, `SELECT query FROM topics WHERE id=?`, p.TopicID).Scan(&p.TopicQuery)
		if rows, err := s.reader.QueryContext(ctx, `SELECT url FROM feed_items WHERE topic_id=? AND url!='' ORDER BY id`, p.TopicID); err == nil {
			for rows.Next() {
				var u string
				if rows.Scan(&u) == nil {
					p.FactSources = append(p.FactSources, u)
				}
			}
			rows.Close()
		}
	}
	for _, c := range m.Cuts {
		shot := PassportShot{ShotID: c.Shot, Scene: c.Scene, StartMs: c.Start, EndMs: c.End}
		err := s.reader.QueryRowContext(ctx, `SELECT sh.source_url, sh.source_title, sh.file_path,
 coalesce((SELECT o.id FROM topic_shots o WHERE o.file_path=sh.file_path AND o.id!=sh.id AND o.created_at<=sh.created_at
  ORDER BY o.created_at, o.id LIMIT 1),'')
 FROM topic_shots sh WHERE sh.id=?`, c.Shot).Scan(&shot.SourceURL, &shot.SourceTitle, &shot.FilePath, &shot.CloneOf)
		shot.Missing = err != nil
		p.Shots = append(p.Shots, shot)
	}
	var qc struct {
		Checks []map[string]any `json:"checks"`
	}
	if json.Unmarshal([]byte(report), &qc) == nil && qc.Checks != nil {
		p.QCChecks = qc.Checks
	}
	return p, nil
}
