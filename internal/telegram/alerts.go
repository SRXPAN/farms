package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"farms/internal/db"
)

// Changes sends only newly completed reviews and failures. No raw diagnostics leave the machine.
func (b *Bot) Changes(ctx context.Context, s *db.Store, since time.Time) error {
	if b == nil {
		return nil
	}
	rows, err := s.Reader().QueryContext(ctx, `
 SELECT v.id,b.name,coalesce(v.script_json,''),coalesce(v.duration_sec,0),v.status,v.qc_status,v.qc_report
 FROM variants v JOIN brands b ON b.id=v.brand_id
 WHERE v.status IN ('REVIEW_BUFFER','READY') AND v.updated_at>=?`, db.FormatTime(since))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, script, state, verdict, report string
		var dur float64
		if err = rows.Scan(&id, &name, &script, &dur, &state, &verdict, &report); err != nil {
			return err
		}
		if verdict == db.QCFailed && state == "REVIEW_BUFFER" {
			var qc struct {
				Reasons []string `json:"reasons"`
			}
			_ = json.Unmarshal([]byte(report), &qc)
			b.Notify(ctx, "qc:"+id, fmt.Sprintf("QC FAIL · %s · %.1f с\n%s\n%s", name, dur, strings.Join(qc.Reasons, "\n"), id), id)
			continue
		}
		var meta struct {
			Hook  string `json:"hook_text"`
			Angle string `json:"angle_title"`
		}
		_ = json.Unmarshal([]byte(script), &meta)
		if meta.Hook == "" {
			meta.Hook = meta.Angle
		}
		b.Notify(ctx, "video:"+id, fmt.Sprintf("%s · %s · %.1f с\n%s\n%s", name, state, dur, meta.Hook, id), id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	failed, err := s.Reader().QueryContext(ctx, `SELECT kind,id FROM (
 SELECT 'source' kind,id,status,updated_at FROM sources UNION ALL
 SELECT 'clip',id,status,updated_at FROM source_clips UNION ALL
 SELECT 'variant',id,status,updated_at FROM variants UNION ALL
 SELECT 'publication',id,status,updated_at FROM publications UNION ALL
 SELECT 'topic',id,status,updated_at FROM topics)
 WHERE status='FAILED' AND updated_at>=?`, db.FormatTime(since))
	if err != nil {
		return err
	}
	defer failed.Close()
	for failed.Next() {
		var kind, id string
		if err = failed.Scan(&kind, &id); err != nil {
			return err
		}
		b.Notify(ctx, "failed:"+id, fmt.Sprintf("FAILED · %s %s", kind, id), "")
	}
	return failed.Err()
}
