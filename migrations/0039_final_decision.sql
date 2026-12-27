-- 0039_final_decision.sql: the check of the finished file, who approved it and what a publication was made of.
-- A decision belongs to one file, one script and one set of evidence. Any other version needs another decision.
CREATE TABLE video_decisions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 variant_id TEXT NOT NULL REFERENCES variants(id) ON DELETE CASCADE,
 video_sha256 TEXT NOT NULL,
 script_sha256 TEXT NOT NULL,
 evidence_sha256 TEXT NOT NULL DEFAULT '',
 rules TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('ready','fix','review','stop','unchecked')),
 score INTEGER NOT NULL CHECK(score BETWEEN 0 AND 100),
 checked INTEGER NOT NULL CHECK(checked BETWEEN 0 AND 100),
 report TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(report)),
 approval TEXT NOT NULL DEFAULT '' CHECK(approval IN ('','auto','manual','force')),
 created_at TEXT NOT NULL
);
CREATE INDEX video_decisions_latest ON video_decisions(variant_id, id DESC);

-- The owner allows the farm to approve genre videos by itself. Off for every brand, old and new.
ALTER TABLE studio_brand_settings ADD COLUMN auto_editor INTEGER NOT NULL DEFAULT 0 CHECK(auto_editor IN (0,1));
-- Hints from the results of published videos in the next scripts, as before. The owner can switch them off.
ALTER TABLE studio_brand_settings ADD COLUMN use_feedback INTEGER NOT NULL DEFAULT 1 CHECK(use_feedback IN (0,1));

-- What a video was when it was planned for publication, next to publication_snapshot. Older publications have no
-- row: their make is unknown and is never guessed.
CREATE TABLE publication_make (
 publication_id TEXT PRIMARY KEY REFERENCES publications(id) ON DELETE CASCADE,
 genre TEXT NOT NULL, show_style TEXT NOT NULL, mascot TEXT NOT NULL, tts_engine TEXT NOT NULL, encoder TEXT NOT NULL,
 cuts INTEGER NOT NULL, punch_ins INTEGER NOT NULL, cta_text TEXT NOT NULL,
 video_sha256 TEXT NOT NULL, rules TEXT NOT NULL, state TEXT NOT NULL, score INTEGER, approval TEXT NOT NULL
);
CREATE TRIGGER publication_make_insert AFTER INSERT ON publications BEGIN
 INSERT INTO publication_make
 SELECT NEW.id,
  coalesce(json_extract(s.script,'$.genre'),''),coalesce(json_extract(s.script,'$.show_style'),''),
  coalesce(json_extract(s.made,'$.mascot'),''),coalesce(json_extract(s.made,'$.tts_engine'),''),coalesce(json_extract(s.made,'$.encoder'),''),
  coalesce(json_array_length(s.made,'$.cuts'),0),coalesce(json_extract(s.made,'$.punch_ins'),0),
  CASE WHEN s.cta_applied=1 THEN coalesce(s.cta_text,'') ELSE '' END,
  coalesce(d.video_sha256,''),coalesce(d.rules,''),coalesce(d.state,''),d.score,coalesce(d.approval,'')
 FROM (SELECT v.id,v.cta_applied,b.cta_text,
   CASE WHEN json_valid(v.script_json) THEN v.script_json ELSE '{}' END script,
   CASE WHEN json_valid(v.render_manifest) THEN v.render_manifest ELSE '{}' END made
   FROM variants v JOIN brands b ON b.id=v.brand_id WHERE v.id=NEW.variant_id) s
 LEFT JOIN video_decisions d ON d.id=(SELECT max(id) FROM video_decisions WHERE variant_id=NEW.variant_id);
END;
CREATE TRIGGER publication_make_immutable BEFORE UPDATE ON publication_make BEGIN
 SELECT RAISE(ABORT,'immutable publication make');
END;

-- Answers taken from the cache. They cost nothing, and without them a cheap video looks like a video nobody has asked about.
CREATE TABLE llm_cache_hits (
 id INTEGER PRIMARY KEY,
 at TEXT NOT NULL,
 job TEXT NOT NULL DEFAULT '',
 variant_id TEXT
);
CREATE INDEX cache_hits_by_variant ON llm_cache_hits(variant_id) WHERE variant_id IS NOT NULL;
CREATE INDEX cache_hits_at ON llm_cache_hits(at);
