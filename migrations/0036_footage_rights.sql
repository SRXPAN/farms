-- What is known about a shot besides its tags, and what the owner decided about its source for one brand.
ALTER TABLE topic_shots ADD COLUMN sha256 TEXT NOT NULL DEFAULT '';
ALTER TABLE topic_shots ADD COLUMN taken_at TEXT NOT NULL DEFAULT '';
ALTER TABLE topic_shots ADD COLUMN look TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(look));
-- rights_key is topic_shots.source_key, or the file itself for an uploaded clip.
CREATE TABLE footage_rights (
 rights_key TEXT NOT NULL CHECK(rights_key<>''),
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('own','contract','press','license','denied')),
 proof TEXT NOT NULL DEFAULT '',
 platforms TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(platforms)),
 attribution INTEGER NOT NULL DEFAULT 0 CHECK(attribution IN (0,1)),
 updated_at TEXT NOT NULL,
 PRIMARY KEY (brand_id,rights_key)
);
-- A withdrawn permission closes the source for every route at once.
DROP VIEW editorial_pool;
CREATE VIEW editorial_pool AS
 SELECT sh.id, sh.topic_id, sh.usage_count + (SELECT COUNT(*) FROM shot_slots r WHERE r.shot_id=sh.id AND r.rendered=0) AS uses
 FROM topic_shots sh JOIN topics t ON t.id=sh.topic_id
 LEFT JOIN footage_memory f ON f.source_key=sh.source_key
 WHERE sh.is_clean=1 AND (f.brand_id IS NULL OR f.brand_id=t.brand_id OR t.share_footage=1)
 AND NOT EXISTS (SELECT 1 FROM footage_rights g WHERE g.brand_id=t.brand_id AND g.kind='denied'
  AND g.rights_key=CASE WHEN sh.source_url='' OR sh.source_url LIKE 'local:%' THEN 'path:'||sh.file_path ELSE sh.source_key END);
