package db

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

// VideoPassport is the provenance of one finished video (OSS #7): every shot with its scene, page
// and clone origin, the script model, the voice, the audio grants and the QC verdict. It answers
// «where does each frame come from» from the Outbox package alone.
type VideoPassport struct {
	Research          json.RawMessage      `json:"research,omitempty"`
	VariantID         string               `json:"variant_id"`
	BrandID           string               `json:"brand_id"`
	TopicID           string               `json:"topic_id,omitempty"`
	TopicQuery        string               `json:"topic_query,omitempty"`
	FactSources       []string             `json:"fact_sources"`
	FactDetails       []PassportFact       `json:"fact_details,omitempty"`
	ReplicationOrigin *PassportReplication `json:"replication_origin,omitempty"`
	ScriptModel       string               `json:"script_model"`
	LLMCost           string               `json:"llm_cost"`
	LLMUsage          VideoUsage           `json:"llm_usage"`
	Voice             string               `json:"voice"`
	TTSEngine         string               `json:"tts_engine"`
	Encoder           string               `json:"encoder"`
	Shots             []PassportShot       `json:"shots"`
	Mascot            string               `json:"mascot,omitempty"`
	MascotProblem     string               `json:"mascot_problem,omitempty"`
	Stage             json.RawMessage      `json:"stage,omitempty"`    // what every scene became: footage, host, scheme or talk
	Speech            json.RawMessage      `json:"speech,omitempty"`   // lines on the timeline and the check against the text
	Beats             json.RawMessage      `json:"beats,omitempty"`    // delivery planned for every scene
	Captions          json.RawMessage      `json:"captions,omitempty"` // measured subtitles
	DriftMs           int64                `json:"drift_ms,omitempty"` // largest distance between a cut and its voice
	Audio             []map[string]any     `json:"audio_assets"`
	QCStatus          string               `json:"qc_status"`
	QCChecks          []map[string]any     `json:"qc_checks"`
	Decision          *PassportDecision    `json:"decision,omitempty"` // nil for a video nobody has compared with its plan
}

// PassportFact captures sanitized provenance metadata from feed_article_facts.
type PassportFact struct {
	SourceURL     string `json:"source_url"`
	Domain        string `json:"domain"`
	Author        string `json:"author,omitempty"`
	PublishedDate string `json:"published_date,omitempty"`
	HeadlineOnly  bool   `json:"headline_only"`
}

// PassportReplication records the winner-replication origin when a variant is a cloned hit.
type PassportReplication struct {
	SourcePublicationID string `json:"source_publication_id"`
	SourceVariantID     string `json:"source_variant_id,omitempty"`
	SourceBrandID       string `json:"source_brand_id,omitempty"`
	TargetBrandID       string `json:"target_brand_id"`
	CreatedAt           string `json:"created_at"`
}

// PassportShot is one cut of the montage and where its footage came from.
type PassportShot struct {
	ShotID       string `json:"shot_id"`
	Scene        int    `json:"scene"`
	StartMs      int64  `json:"start_ms"`
	EndMs        int64  `json:"end_ms"`
	SourceURL    string `json:"source_url"`
	SourceTitle  string `json:"source_title"`
	Author       string `json:"author,omitempty"`
	LicenseTerms string `json:"license_terms,omitempty"`
	CapturedAt   string `json:"captured_at,omitempty"`
	FilePath     string `json:"-"`
	SHA256       string `json:"sha256,omitempty"` // filled by the exporter from the file itself
	CloneOf      string `json:"clone_of,omitempty"`
	Missing      bool   `json:"missing,omitempty"`
	// What was known about the rights and why the shot stands in its scene. The proof itself stays private.
	TakenAt     string   `json:"taken_at,omitempty"`
	RightsKind  string   `json:"rights_kind,omitempty"`
	Derivatives bool     `json:"derivatives_allowed"`
	Attribution bool     `json:"attribution_required"`
	Platforms   []string `json:"platforms,omitempty"`
	Role        string   `json:"picture_kind,omitempty"` // event, archive, illustration
	ChosenBy    string   `json:"chosen_by,omitempty"`
	Label       string   `json:"label,omitempty"`
	Reason      string   `json:"reason,omitempty"`
}

// BuildVideoPassport reads the passport of a variant; shot file hashes are added by the caller.
func (s *Store) BuildVideoPassport(ctx context.Context, variantID string) (VideoPassport, error) {
	p := VideoPassport{
		VariantID:   variantID,
		FactSources: []string{},
		Shots:       []PassportShot{},
		Audio:       []map[string]any{},
		QCChecks:    []map[string]any{},
	}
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
		Mascot  string           `json:"mascot"`
		Problem string           `json:"mascot_problem"`
		Stage   json.RawMessage  `json:"stage"`
		Speech  json.RawMessage  `json:"speech"`
		Beats   json.RawMessage  `json:"beats"`
		Caps    json.RawMessage  `json:"captions"`
		Drift   int64            `json:"drift_ms"`
		Cuts    []struct {
			Shot         string `json:"shot_id"`
			Scene        int    `json:"scene"`
			Start        int64  `json:"start_ms"`
			End          int64  `json:"end_ms"`
			Author       string `json:"author"`
			LicenseTerms string `json:"license_terms"`
			CapturedAt   string `json:"captured_at"`
		} `json:"cuts"`
	}
	if json.Unmarshal([]byte(manifest), &m) != nil {
		return p, errors.New("пошкоджено маніфест монтажу")
	}
	p.ScriptModel, p.Voice, p.TTSEngine, p.Encoder = m.Model, m.Voice, m.Engine, m.Encoder
	p.Mascot, p.MascotProblem, p.Stage = m.Mascot, m.Problem, m.Stage
	p.Speech, p.Beats, p.Captions, p.DriftMs = m.Speech, m.Beats, m.Caps, m.Drift
	if m.Audio != nil {
		p.Audio = m.Audio
	}
	if p.LLMUsage, err = s.VideoUsage(ctx, variantID); err != nil {
		return p, err
	}
	p.LLMCost = p.LLMUsage.String()
	p.ReplicationOrigin = s.passportReplicationOrigin(ctx, variantID)

	var sb struct {
		TopicID string `json:"topic_id"`
	}
	_ = json.Unmarshal([]byte(script), &sb)
	p.TopicID = sb.TopicID
	if p.TopicID != "" {
		_ = s.reader.QueryRowContext(ctx, `SELECT query FROM topics WHERE id=?`, p.TopicID).Scan(&p.TopicQuery)
		p.Research, err = s.VideoResearch(ctx, variantID)
		if err != nil {
			return p, err
		}
		if len(p.Research) > 0 {
			var snapshot struct {
				Sources []PassportFact `json:"sources"`
			}
			if err = json.Unmarshal(p.Research, &snapshot); err != nil {
				return p, err
			}
			p.FactDetails = snapshot.Sources
			for _, f := range snapshot.Sources {
				p.FactSources = append(p.FactSources, f.SourceURL)
			}
		} else {
			p.FactSources = s.passportFactSources(ctx, p.TopicID)
			p.FactDetails = s.passportFactDetails(ctx, p.TopicID)
		}
	}
	picks, err := s.passportPicks(ctx, p.BrandID, script, variantID)
	if err != nil {
		return p, err
	}
	for _, c := range m.Cuts {
		if c.Shot == "" && len(m.Stage) > 0 { // drawn by the farm: described in the stage, never as footage
			continue
		}
		shot := PassportShot{
			ShotID:       c.Shot,
			Scene:        c.Scene,
			StartMs:      c.Start,
			EndMs:        c.End,
			Author:       strings.TrimSpace(c.Author),
			LicenseTerms: strings.TrimSpace(c.LicenseTerms),
			CapturedAt:   strings.TrimSpace(c.CapturedAt),
		}
		var captured, author, license string
		err := s.reader.QueryRowContext(ctx, `SELECT sh.source_url, sh.source_title, sh.file_path,
 coalesce((SELECT o.id FROM topic_shots o WHERE o.file_path=sh.file_path AND o.id!=sh.id AND o.created_at<=sh.created_at
  ORDER BY o.created_at, o.id LIMIT 1),''),
 coalesce((SELECT tf.created_at FROM topic_footage tf WHERE tf.topic_id=sh.topic_id AND tf.source_url=sh.source_url LIMIT 1),''), sh.author, sh.license_terms
 FROM topic_shots sh WHERE sh.id=?`, c.Shot).
			Scan(&shot.SourceURL, &shot.SourceTitle, &shot.FilePath, &shot.CloneOf, &captured, &author, &license)
		shot.Missing = err != nil
		shot.SourceURL = sanitizeSourceURL(shot.SourceURL)
		if shot.Author == "" {
			shot.Author = author
		}
		if shot.LicenseTerms == "" {
			shot.LicenseTerms = license
		}
		if shot.CapturedAt == "" && captured != "" {
			shot.CapturedAt = captured
		}
		picks.describe(&shot)
		p.Shots = append(p.Shots, shot)
	}
	var qc struct {
		Checks []map[string]any `json:"checks"`
	}
	if json.Unmarshal([]byte(report), &qc) == nil && qc.Checks != nil {
		p.QCChecks = qc.Checks
	}
	p.Decision, err = s.passportDecision(ctx, variantID)
	return p, err
}

func (s *Store) passportFactSources(ctx context.Context, topicID string) []string {
	out := []string{}
	rows, err := s.reader.QueryContext(ctx, `SELECT url FROM feed_items WHERE topic_id=? AND url!='' ORDER BY id`, topicID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			if clean := sanitizeSourceURL(u); clean != "" {
				out = append(out, clean)
			}
		}
	}
	return out
}

func (s *Store) passportFactDetails(ctx context.Context, topicID string) []PassportFact {
	rows, err := s.reader.QueryContext(ctx, `SELECT f.source_url, f.domain, coalesce(f.author,''), coalesce(f.published_date,''), f.headline_only
 FROM feed_article_facts f
 JOIN feed_items i ON i.id = f.feed_item_id
 WHERE i.topic_id = ?
 ORDER BY f.extracted_at DESC, f.feed_item_id ASC`, topicID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PassportFact
	for rows.Next() {
		var f PassportFact
		var headlineOnly int
		if rows.Scan(&f.SourceURL, &f.Domain, &f.Author, &f.PublishedDate, &headlineOnly) == nil {
			f.SourceURL = sanitizeSourceURL(f.SourceURL)
			f.HeadlineOnly = headlineOnly == 1
			out = append(out, f)
		}
	}
	return out
}

func (s *Store) passportReplicationOrigin(ctx context.Context, variantID string) *PassportReplication {
	var r PassportReplication
	err := s.reader.QueryRowContext(ctx, `SELECT vr.source_publication_id, vr.source_variant_id, coalesce(sv.brand_id,''), vr.target_brand_id, vr.created_at
 FROM variant_replications vr
 LEFT JOIN variants sv ON sv.id = vr.source_variant_id
 WHERE vr.target_variant_id = ?
 ORDER BY vr.created_at DESC, vr.id ASC
 LIMIT 1`, variantID).Scan(&r.SourcePublicationID, &r.SourceVariantID, &r.SourceBrandID, &r.TargetBrandID, &r.CreatedAt)
	if err != nil {
		return nil
	}
	return &r
}

var sensitiveQueryKeys = map[string]struct{}{
	"token": {}, "access_token": {}, "id_token": {}, "refresh_token": {},
	"sig": {}, "signature": {}, "expires": {}, "exp": {},
	"key": {}, "apikey": {}, "api_key": {}, "auth": {},
	"authorization": {}, "hmac": {}, "hdnea": {}, "hdnts": {},
	"policy": {}, "key-pair-id": {}, "secret": {}, "credential": {},
	"credentials": {}, "jwt": {}, "session": {}, "session_id": {}, "sas": {},
}

func isSensitiveQueryParam(key string) bool {
	lk := strings.ToLower(strings.TrimSpace(key))
	if _, ok := sensitiveQueryKeys[lk]; ok {
		return true
	}
	return strings.HasPrefix(lk, "x-amz-") ||
		strings.HasPrefix(lk, "x-goog-") ||
		strings.HasPrefix(lk, "x-ms-") ||
		strings.HasPrefix(lk, "x-signature") ||
		strings.HasSuffix(lk, "_token") ||
		strings.HasSuffix(lk, "_sig") ||
		strings.HasSuffix(lk, "_signature")
}

// SanitizeSourceURL removes credentials, fragments, and temporary/signed query parameters
// from a URL before persisting it in passport.json.
func SanitizeSourceURL(raw string) string {
	return sanitizeSourceURL(raw)
}

func sanitizeSourceURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		clean := trimmed
		if i := strings.IndexByte(clean, '#'); i >= 0 {
			clean = clean[:i]
		}
		if i := strings.IndexByte(clean, '?'); i >= 0 {
			clean = clean[:i]
		}
		if schemeEnd := strings.Index(clean, "://"); schemeEnd >= 0 {
			rest := clean[schemeEnd+3:]
			if at := strings.IndexByte(rest, '@'); at >= 0 {
				slash := strings.IndexByte(rest, '/')
				if slash < 0 || at < slash {
					clean = clean[:schemeEnd+3] + rest[at+1:]
				}
			}
		}
		return clean
	}
	if strings.EqualFold(u.Scheme, "file") {
		return ""
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	u.ForceQuery = false
	if u.RawQuery != "" {
		q := u.Query()
		for k := range q {
			if isSensitiveQueryParam(k) {
				q.Del(k)
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String()
}
