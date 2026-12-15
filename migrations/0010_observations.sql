-- Public cohorts are tied to the actual time of an observation. Never backdate a late read.
ALTER TABLE publications ADD COLUMN metrics_retry_at TEXT;
ALTER TABLE publications ADD COLUMN metrics_failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE source_channels ADD COLUMN retry_at TEXT;
ALTER TABLE source_channels ADD COLUMN poll_failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE platform_accounts ADD COLUMN shield_reason TEXT NOT NULL DEFAULT 'NO_DATA';
ALTER TABLE platform_accounts ADD COLUMN reach_baseline INTEGER;
ALTER TABLE platform_accounts ADD COLUMN reach_threshold INTEGER;
CREATE INDEX idx_public_age ON publications(status,studio_visibility,published_at,metrics_retry_at);
CREATE INDEX idx_shield_recent ON publications(account_id,published_at DESC) WHERE status='PUBLISHED' AND studio_visibility='public';
CREATE INDEX idx_angle_variant ON topic_angles(variant_id,used_at DESC);
CREATE TABLE metric_ages (
 hours INTEGER PRIMARY KEY,
 tolerance INTEGER NOT NULL
);
-- Tolerance in seconds. Collector targets nominal age, owner imports may be slightly early.
INSERT INTO metric_ages VALUES(2,1800),(6,3600),(24,7200),(72,21600),(168,43200),(720,86400);
ALTER TABLE publication_metrics ADD COLUMN retention_bp INTEGER CHECK(retention_bp BETWEEN 0 AND 100000);
ALTER TABLE publication_metrics ADD COLUMN subscribers_delta INTEGER;
ALTER TABLE publication_metrics ADD COLUMN origin TEXT NOT NULL DEFAULT 'legacy' CHECK(origin IN ('legacy','extractor','owner','manual'));
CREATE TABLE cohort_samples (
 publication_id TEXT NOT NULL REFERENCES publications(id),
 hours INTEGER NOT NULL REFERENCES metric_ages(hours),
 metric_id INTEGER NOT NULL REFERENCES publication_metrics(id),
 PRIMARY KEY(publication_id,hours)
);
CREATE VIEW possible_samples AS
 SELECT m.publication_id,a.hours,m.id metric_id,m.origin,m.collected_at,
 abs(unixepoch(m.collected_at)-unixepoch(p.published_at)-a.hours*3600) drift
 FROM publication_metrics m JOIN publications p ON p.id=m.publication_id JOIN metric_ages a
 WHERE p.status='PUBLISHED' AND p.studio_visibility='public' AND m.views IS NOT NULL AND
 abs(unixepoch(m.collected_at)-unixepoch(p.published_at)-a.hours*3600)<=a.tolerance;
INSERT INTO cohort_samples SELECT publication_id,hours,metric_id FROM (
 SELECT *,row_number() OVER(PARTITION BY publication_id,hours ORDER BY drift,metric_id DESC) r FROM possible_samples
) WHERE r=1;
CREATE TRIGGER metric_cohort AFTER INSERT ON publication_metrics WHEN NEW.views IS NOT NULL BEGIN
 INSERT INTO cohort_samples(publication_id,hours,metric_id)
 SELECT publication_id,hours,metric_id FROM possible_samples WHERE metric_id=NEW.id
 ON CONFLICT(publication_id,hours) DO UPDATE SET metric_id=excluded.metric_id
 WHERE NEW.origin='owner' OR (SELECT origin FROM publication_metrics WHERE id=cohort_samples.metric_id)!='owner'
 AND (SELECT drift FROM possible_samples WHERE metric_id=NEW.id)<(SELECT drift FROM possible_samples WHERE metric_id=cohort_samples.metric_id);
END;

-- Snapshot on scheduling. Backfilled rows are marked as historical, not reconstructed observations.
CREATE TABLE publication_snapshot (
 publication_id TEXT PRIMARY KEY REFERENCES publications(id),
 hook TEXT NOT NULL, angle TEXT NOT NULL, voice TEXT NOT NULL, preset TEXT NOT NULL,
 cta INTEGER NOT NULL, template TEXT NOT NULL, model TEXT NOT NULL, language TEXT NOT NULL,
 duration_sec REAL, legacy INTEGER NOT NULL
);
CREATE VIEW current_parameters AS
 SELECT p.id publication_id,
 coalesce(json_extract(CASE WHEN json_valid(v.script_json) THEN v.script_json END,'$.hook_text'),'') hook,
 coalesce((SELECT a.angle_title FROM topic_angles a WHERE a.variant_id=v.id ORDER BY used_at DESC LIMIT 1),'') angle,
 coalesce(json_extract(v.render_manifest,'$.voice'),v.voice_id,'') voice,v.duration_preset preset,
 v.cta_applied cta,coalesce(v.template_id,'') template,coalesce(json_extract(v.render_manifest,'$.script_model'),'') model,
 v.language,v.duration_sec FROM publications p JOIN variants v ON v.id=p.variant_id;
INSERT INTO publication_snapshot SELECT *,1 FROM current_parameters;
CREATE TRIGGER snapshot_publication AFTER INSERT ON publications BEGIN
 INSERT INTO publication_snapshot SELECT *,0 FROM current_parameters WHERE publication_id=NEW.id;
END;
CREATE TRIGGER immutable_parameters BEFORE UPDATE ON publication_snapshot BEGIN
 SELECT RAISE(ABORT,'immutable publication snapshot');
END;
