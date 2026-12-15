-- One owner per canonical source. Sharing is opt-in on the borrowing topic.
ALTER TABLE topics ADD COLUMN share_footage INTEGER NOT NULL DEFAULT 0 CHECK(share_footage IN (0,1));
ALTER TABLE topic_shots ADD COLUMN source_key TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_shots_canonical ON topic_shots(source_key,topic_id);
CREATE TABLE footage_memory (
 source_key TEXT PRIMARY KEY,
 source_url TEXT NOT NULL,
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE
);
CREATE TABLE shot_slots (
 shot_id TEXT NOT NULL REFERENCES topic_shots(id) ON DELETE CASCADE,
 variant_id TEXT NOT NULL REFERENCES variants(id) ON DELETE CASCADE,
 rendered INTEGER NOT NULL DEFAULT 0 CHECK(rendered IN (0,1)),
 PRIMARY KEY (shot_id,variant_id)
);
CREATE INDEX idx_slots_variant ON shot_slots(variant_id,shot_id);
-- Backfill reservations for existing drafts and last successful edits.
INSERT OR IGNORE INTO shot_slots(shot_id,variant_id,rendered)
 SELECT sh.id,v.id,1 FROM variants v JOIN json_each(CASE WHEN json_valid(v.render_manifest) THEN v.render_manifest END,'$.cuts') j
 JOIN topic_shots sh ON sh.id=json_extract(j.value,'$.shot_id') WHERE v.recipe_id='topic_autopilot';
INSERT OR IGNORE INTO shot_slots(shot_id,variant_id)
 SELECT sh.id,v.id FROM variants v JOIN json_each(CASE WHEN json_valid(v.script_json) THEN v.script_json END,'$.shot_ids') j
 JOIN topic_shots sh ON sh.id=j.value WHERE v.recipe_id='topic_autopilot' AND v.status IN ('MUTATED','RENDERING');
CREATE VIEW editorial_pool AS
 SELECT sh.id, sh.topic_id, sh.usage_count + (SELECT COUNT(*) FROM shot_slots r WHERE r.shot_id=sh.id AND r.rendered=0) AS uses
 FROM topic_shots sh JOIN topics t ON t.id=sh.topic_id
 LEFT JOIN footage_memory f ON f.source_key=sh.source_key
 WHERE sh.is_clean=1 AND (f.brand_id IS NULL OR f.brand_id=t.brand_id OR t.share_footage=1);

-- Each number is bound to an immutable triplet of contact sheets, even across restarts.
CREATE TABLE vision_queue (
 shot_id TEXT PRIMARY KEY REFERENCES topic_shots(id) ON DELETE CASCADE,
 shot_number INTEGER NOT NULL CHECK(shot_number>0),
 first_number INTEGER NOT NULL, sheet_size INTEGER NOT NULL CHECK(sheet_size BETWEEN 1 AND 16),
 paths_json TEXT NOT NULL CHECK(json_valid(paths_json) AND json_array_length(paths_json)=3)
);
CREATE INDEX idx_vision_sheet ON vision_queue(paths_json,shot_number);

-- Donors imported from subscriptions stay scoped to the requesting brands.
CREATE TABLE source_brands (
 channel_id TEXT NOT NULL REFERENCES source_channels(id) ON DELETE CASCADE,
 source_id TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 PRIMARY KEY (source_id,brand_id,channel_id)
);
CREATE INDEX idx_source_channels_owner ON source_brands(channel_id,source_id);
CREATE VIEW subscribed_sources AS SELECT DISTINCT sb.source_id,sb.brand_id
 FROM source_brands sb JOIN source_channels ch ON ch.id=sb.channel_id AND ch.brand_id=sb.brand_id
 JOIN brands b ON b.id=sb.brand_id WHERE ch.status='ACTIVE' AND b.status='ACTIVE';
ALTER TABLE sources ADD COLUMN channel_scoped INTEGER NOT NULL DEFAULT 0 CHECK(channel_scoped IN (0,1));
CREATE INDEX idx_subscribed_jobs ON sources(channel_scoped,status,next_retry_at);
CREATE INDEX idx_clips_source_status ON source_clips(source_id,status);
CREATE INDEX idx_shots_by_use ON topic_shots(topic_id,is_clean,usage_count,last_used_at);
