-- Who made the footage and under which terms, as reported by the platform. Empty = unknown.
ALTER TABLE topic_shots ADD COLUMN author TEXT NOT NULL DEFAULT '';
ALTER TABLE topic_shots ADD COLUMN license_terms TEXT NOT NULL DEFAULT '';
-- A script is written before its video exists, so its calls are joined to the video afterwards by
-- the opaque job key. Calls made before this version stay without a video.
ALTER TABLE llm_usage ADD COLUMN job TEXT NOT NULL DEFAULT '';
ALTER TABLE llm_usage ADD COLUMN variant_id TEXT;
CREATE INDEX usage_by_variant ON llm_usage(variant_id) WHERE variant_id IS NOT NULL;
CREATE INDEX usage_unlinked_job ON llm_usage(job) WHERE variant_id IS NULL AND job<>'';
