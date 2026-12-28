package db

import (
	"context"
	"fmt"
)

// CostRow is what one piece of work cost on one day. An empty video means calls that belong to no video:
// topics, footage and trials.
type CostRow struct {
	Day       string `json:"day"`
	VariantID string `json:"variant_id"`
	Calls     int    `json:"calls"`
	Local     int    `json:"local"`
	Failed    int    `json:"failed"`
	Tokens    int64  `json:"tokens"`
	Micro     int64  `json:"cost_micro"`
	Unpriced  int    `json:"unpriced"`
}

// CostHistory lists the latest calls of the text models by day and by video.
func (s *Store) CostHistory(ctx context.Context, limit int) ([]CostRow, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT substr(at,1,10) AS day, coalesce(variant_id,''), count(*), sum(local), sum(success=0),
 coalesce(sum(coalesce(input_tokens,0)+coalesce(output_tokens,0)),0), coalesce(sum(cost_micro),0), sum(cost_micro IS NULL AND local=0)
 FROM llm_usage GROUP BY day, coalesce(variant_id,'') ORDER BY day DESC, max(id) DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CostRow{}
	for rows.Next() {
		var c CostRow
		if err := rows.Scan(&c.Day, &c.VariantID, &c.Calls, &c.Local, &c.Failed, &c.Tokens, &c.Micro, &c.Unpriced); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// StoppedWork is a work that did not finish, without a word of its content.
type StoppedWork struct {
	Kind, ID, Status, Code, Reason, At string
	Retries                            int
}

func (s *Store) StoppedWork(ctx context.Context, limit int) ([]StoppedWork, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT * FROM (
 SELECT 'відео', id, status, coalesce(error_code,''), coalesce(error_reason,''), updated_at AS at, retry_count FROM variants
  WHERE status IN ('FAILED','QUARANTINE') OR qc_status='FAILED' OR (error_reason IS NOT NULL AND error_reason<>'')
 UNION ALL SELECT 'джерело', id, status, coalesce(error_code,''), coalesce(error_reason,''), updated_at, retry_count FROM sources WHERE error_reason IS NOT NULL AND error_reason<>''
 UNION ALL SELECT 'публікація', id, status, coalesce(error_code,''), coalesce(error_reason,''), updated_at, retry_count FROM publications WHERE error_reason IS NOT NULL AND error_reason<>''
 UNION ALL SELECT 'тема', id, status, '', error_reason, updated_at, 0 FROM topics WHERE error_reason IS NOT NULL AND error_reason<>''
 UNION ALL SELECT 'хмарні малюнки', id, state, '', note, updated_at, 0 FROM cloud_orders WHERE note<>''
 ) ORDER BY at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoppedWork
	for rows.Next() {
		var w StoppedWork
		if err := rows.Scan(&w.Kind, &w.ID, &w.Status, &w.Code, &w.Reason, &w.At, &w.Retries); err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// StateCount is a number of rows of one table in one state.
type StateCount struct {
	Table, Status string
	Count         int
}

func (s *Store) StateCounts(ctx context.Context) ([]StateCount, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT 'бренди', status, count(*) FROM brands GROUP BY status
 UNION ALL SELECT 'канали', account_status, count(*) FROM platform_accounts GROUP BY account_status
 UNION ALL SELECT 'теми', status, count(*) FROM topics GROUP BY status
 UNION ALL SELECT 'джерела', status, count(*) FROM sources GROUP BY status
 UNION ALL SELECT 'відео', status, count(*) FROM variants GROUP BY status
 UNION ALL SELECT 'публікації', status, count(*) FROM publications GROUP BY status`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StateCount
	for rows.Next() {
		var c StateCount
		if err := rows.Scan(&c.Table, &c.Status, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// privateColumns hold what a person has typed or what tells who the person is.
var privateColumns = map[string][]string{
	"brands":                {"name", "slug", "niche", "persona_prompt", "offer_url", "cta_text", "utm_campaign"},
	"platform_accounts":     {"handle", "adb_serial", "profile_dir", "cta_text_override", "mission", "proxy_env_key"},
	"proxies":               {"label", "last_ip", "secret_ref", "rotation_url_ref"},
	"proxy_states":          {"env_key", "last_ip"},
	"topics":                {"query", "angle_brief", "search_modifiers"},
	"topic_angles":          {"angle_title", "hook_summary"},
	"topic_shots":           {"source_title", "author", "source_url"},
	"sources":               {"title", "url", "external_id"},
	"source_channels":       {"channel_url"},
	"publications":          {"caption_text", "post_url", "external_post_id", "tracking_url", "redirect_slug"},
	"brand_offers":          {"title", "description", "url", "badge"},
	"brand_feeds":           {"target"},
	"channel_campaigns":     {"client_name", "cta_text", "offer_url", "brief"},
	"android_devices":       {"serial", "label", "wifi_proxy_host", "proxy_env_key"},
	"studio_brand_settings": {"custom_instruction", "pronunciation"},
	"feed_items":            {"title", "url"},
	"cloud_orders":          {"name", "look"},
}

// PrivateWords returns the names, texts and addresses of the farm, so a report for support can leave them out.
func (s *Store) PrivateWords(ctx context.Context) ([]string, error) {
	var out []string
	for table, columns := range privateColumns {
		for _, column := range columns {
			rows, err := s.reader.QueryContext(ctx, fmt.Sprintf("SELECT DISTINCT %s FROM %s WHERE %[1]s IS NOT NULL AND %[1]s<>''", column, table))
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", table, column, err)
			}
			for rows.Next() {
				var v string
				if err := rows.Scan(&v); err != nil {
					rows.Close()
					return nil, err
				}
				out = append(out, v)
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
