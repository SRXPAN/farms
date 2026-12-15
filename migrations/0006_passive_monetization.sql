-- Phase 6A: duration presets, CTA rotation, automated QC and unattended operation.
ALTER TABLE brands ADD COLUMN target_duration_preset TEXT NOT NULL DEFAULT 'short_40s'
 CHECK(target_duration_preset IN ('short_40s','rewards_70s'));
ALTER TABLE brands ADD COLUMN cta_rotation_mode TEXT NOT NULL DEFAULT 'ratio_80_20'
 CHECK(cta_rotation_mode IN ('always','ratio_80_20','off'));
-- Number of rotation slots already used by generated videos. Every fifth one carries the CTA.
ALTER TABLE brands ADD COLUMN cta_slot INTEGER NOT NULL DEFAULT 0 CHECK(cta_slot>=0);
ALTER TABLE brands ADD COLUMN auto_approve_policy TEXT NOT NULL DEFAULT 'manual'
 CHECK(auto_approve_policy IN ('manual','qc_pass'));
UPDATE brands SET auto_approve_policy='qc_pass' WHERE auto_approve=1;
-- `factory brand add --auto-approve` still writes the original flag.
CREATE TRIGGER brand_auto_approve AFTER INSERT ON brands WHEN NEW.auto_approve=1
BEGIN
 UPDATE brands SET auto_approve_policy='qc_pass' WHERE id=NEW.id;
END;

-- NULL inherits the brand setting.
ALTER TABLE topics ADD COLUMN target_duration_preset TEXT
 CHECK(target_duration_preset IN ('short_40s','rewards_70s'));
ALTER TABLE topics ADD COLUMN cta_rotation_mode TEXT
 CHECK(cta_rotation_mode IN ('always','ratio_80_20','off'));
ALTER TABLE topics ADD COLUMN auto_approve_policy TEXT
 CHECK(auto_approve_policy IN ('manual','qc_pass'));
ALTER TABLE topics ADD COLUMN scout_round INTEGER NOT NULL DEFAULT 0 CHECK(scout_round>=0);

ALTER TABLE variants ADD COLUMN duration_preset TEXT NOT NULL DEFAULT 'short_40s'
 CHECK(duration_preset IN ('short_40s','rewards_70s'));
ALTER TABLE variants ADD COLUMN qc_status TEXT NOT NULL DEFAULT 'PENDING'
 CHECK(qc_status IN ('PENDING','PASSED','FAILED'));
ALTER TABLE variants ADD COLUMN qc_report TEXT NOT NULL DEFAULT '{}';
ALTER TABLE variants ADD COLUMN cta_applied INTEGER NOT NULL DEFAULT 0 CHECK(cta_applied IN (0,1));
ALTER TABLE variants ADD COLUMN resolved_offer_url TEXT NOT NULL DEFAULT '';
-- Until now every script of a commercial brand carried its CTA.
UPDATE variants SET cta_applied=1,
 resolved_offer_url=(SELECT offer_url FROM brands WHERE id=variants.brand_id)
 WHERE status NOT IN ('PENDING','MUTATING') AND (
 EXISTS(SELECT 1 FROM brands b WHERE b.id=variants.brand_id AND (trim(b.cta_text)!='' OR trim(b.offer_url)!=''))
 OR EXISTS(SELECT 1 FROM platform_accounts a WHERE a.brand_id=variants.brand_id AND coalesce(trim(a.cta_text_override),'')!=''));

-- Footage already downloaded for a topic. Survives deleted shots and videos without usable plans.
CREATE TABLE topic_footage (
 topic_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
 source_url TEXT NOT NULL,
 created_at TEXT NOT NULL,
 PRIMARY KEY(topic_id,source_url)
);
INSERT INTO topic_footage(topic_id,source_url,created_at)
 SELECT topic_id,source_url,min(created_at) FROM topic_shots GROUP BY topic_id,source_url;
UPDATE topics SET scout_round=1 WHERE EXISTS(SELECT 1 FROM topic_footage WHERE topic_id=topics.id);

-- One evening report per local day, also after a restart.
CREATE TABLE telegram_digests (
 day TEXT PRIMARY KEY,
 sent_at TEXT NOT NULL
);
