-- Missions, queue priorities, temporary client campaigns and ban recovery. Additive only.
-- A channel is a platform_accounts row. Its passport (proxy key, region, brand with the brand's
-- language and timezone) is changed by the owner alone: automation reads it and never writes it.
-- The account state already exists: account_status BANNED, COOLDOWN (pause) and session_status
-- NEEDS_LOGIN. Only the ban details are new.

ALTER TABLE platform_accounts ADD COLUMN base_mission TEXT NOT NULL DEFAULT 'growth'
 CHECK(base_mission IN ('client_order','own_product','growth','warmup'));
ALTER TABLE platform_accounts ADD COLUMN mission TEXT NOT NULL DEFAULT 'growth'
 CHECK(mission IN ('client_order','own_product','growth','warmup'));
ALTER TABLE platform_accounts ADD COLUMN base_priority INTEGER NOT NULL DEFAULT 3 CHECK(base_priority BETWEEN 1 AND 4);
ALTER TABLE platform_accounts ADD COLUMN priority INTEGER NOT NULL DEFAULT 3 CHECK(priority BETWEEN 1 AND 4);
ALTER TABLE platform_accounts ADD COLUMN banned_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE platform_accounts ADD COLUMN banned_at TEXT;

-- Channels whose brand already sells something keep publishing its CTA after the upgrade:
-- growth carries no advertising, so these start as own_product (P2) instead of growth (P3).
UPDATE platform_accounts SET base_mission='own_product', mission='own_product', base_priority=2, priority=2
 WHERE brand_id IN (SELECT id FROM brands WHERE trim(cta_text)!='' OR trim(offer_url)!='');
CREATE INDEX accounts_priority ON platform_accounts(brand_id, priority);
-- New channels follow the same rule, whichever path creates them; the owner can change it later.
CREATE TRIGGER account_default_mission AFTER INSERT ON platform_accounts
WHEN NEW.base_mission='growth' AND NEW.mission='growth' AND EXISTS (SELECT 1 FROM brands b
 WHERE b.id=NEW.brand_id AND (trim(b.cta_text)!='' OR trim(b.offer_url)!=''))
BEGIN
 UPDATE platform_accounts SET base_mission='own_product', mission='own_product', base_priority=2, priority=2 WHERE id=NEW.id;
END;

-- A proxy is its env key name (PROXY_…). The value never enters the database. No row means active.
-- A burned key stays visible and is never offered to a new account by default.
CREATE TABLE proxy_states (
 env_key TEXT PRIMARY KEY CHECK(env_key GLOB 'PROXY_[A-Z0-9_]*' AND length(env_key) BETWEEN 7 AND 86),
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','burned','disabled')),
 burned_at TEXT,
 burned_reason TEXT NOT NULL DEFAULT '',
 last_ip TEXT NOT NULL DEFAULT '',
 last_checked_at TEXT,
 updated_at TEXT NOT NULL
);
INSERT INTO proxy_states(env_key, updated_at)
 SELECT DISTINCT k, strftime('%Y-%m-%dT%H:%M:%fZ','now') FROM (
  SELECT proxy_env_key k FROM platform_accounts UNION SELECT proxy_env_key FROM android_devices)
 WHERE k GLOB 'PROXY_[A-Z0-9_]*' AND length(k) BETWEEN 7 AND 86;

-- A client campaign rides on an existing channel: every N-th new publication carries the client's
-- CTA until target_videos are delivered or ends_at passes, then the channel returns to base_mission.
CREATE TABLE channel_campaigns (
 id TEXT PRIMARY KEY CHECK(id GLOB 'camp_*'),
 channel_id TEXT NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE,
 client_name TEXT NOT NULL CHECK(length(trim(client_name)) BETWEEN 1 AND 80),
 cta_text TEXT NOT NULL DEFAULT '' CHECK(length(cta_text) <= 280),
 offer_url TEXT NOT NULL DEFAULT '',
 every_n_videos INTEGER NOT NULL DEFAULT 1 CHECK(every_n_videos BETWEEN 1 AND 20),
 target_videos INTEGER CHECK(target_videos IS NULL OR target_videos BETWEEN 1 AND 500),
 delivered_videos INTEGER NOT NULL DEFAULT 0 CHECK(delivered_videos >= 0),
 seen_videos INTEGER NOT NULL DEFAULT 0 CHECK(seen_videos >= 0),
 ends_at TEXT,
 active INTEGER NOT NULL DEFAULT 1 CHECK(active IN (0,1)),
 ended_at TEXT,
 end_reason TEXT NOT NULL DEFAULT '' CHECK(end_reason IN ('','target','deadline','manual')),
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL,
 CHECK(target_videos IS NOT NULL OR ends_at IS NOT NULL),
 CHECK(trim(cta_text)!='' OR offer_url!='')
);
CREATE UNIQUE INDEX channel_campaigns_active ON channel_campaigns(channel_id) WHERE active=1;
ALTER TABLE publications ADD COLUMN campaign_id TEXT REFERENCES channel_campaigns(id) ON DELETE SET NULL;
CREATE INDEX publications_campaign ON publications(campaign_id) WHERE campaign_id IS NOT NULL;

-- Why a channel changed or why a job was refused, shown in the channel studio and the queue strip.
CREATE TABLE channel_events (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 channel_id TEXT NOT NULL REFERENCES platform_accounts(id) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('mission','campaign_start','campaign_end','ban','recovery',
  'proxy_burned','guard_reject','guard_hold')),
 ref_id TEXT NOT NULL DEFAULT '',
 message TEXT NOT NULL,
 created_at TEXT NOT NULL
);
CREATE INDEX channel_events_channel ON channel_events(channel_id, id);
CREATE INDEX channel_events_created ON channel_events(created_at);

-- Every delivery path (manual confirmation, Studio, phone, Meta) ends in this status change, so the
-- count cannot be skipped. Reaching the target ends the campaign and restores the base mission.
CREATE TRIGGER campaign_delivery AFTER UPDATE OF status ON publications
WHEN NEW.campaign_id IS NOT NULL AND NEW.status IN ('PUBLISHED','DRAFT_UPLOADED')
 AND OLD.status NOT IN ('PUBLISHED','DRAFT_UPLOADED')
BEGIN
 UPDATE channel_campaigns SET delivered_videos=delivered_videos+1, updated_at=NEW.updated_at WHERE id=NEW.campaign_id;
 UPDATE channel_campaigns SET active=0, ended_at=NEW.updated_at, end_reason='target', updated_at=NEW.updated_at
  WHERE id=NEW.campaign_id AND active=1 AND target_videos IS NOT NULL AND delivered_videos>=target_videos;
 INSERT INTO channel_events(channel_id, kind, ref_id, message, created_at)
  SELECT channel_id, 'campaign_end', id,
   'Кампанію «' || client_name || '» завершено: ' || delivered_videos || ' з ' || target_videos || ' відео', NEW.updated_at
  FROM channel_campaigns WHERE id=NEW.campaign_id AND active=0 AND end_reason='target' AND ended_at=NEW.updated_at;
 UPDATE platform_accounts SET mission=base_mission, priority=base_priority, updated_at=NEW.updated_at
  WHERE mission='client_order' AND id=(SELECT channel_id FROM channel_campaigns
   WHERE id=NEW.campaign_id AND active=0 AND end_reason='target' AND ended_at=NEW.updated_at)
   AND NOT EXISTS (SELECT 1 FROM channel_campaigns c WHERE c.channel_id=platform_accounts.id AND c.active=1);
END;

-- Routing follows the mission: a video carrying the brand CTA goes only to channels whose base
-- mission sells (own_product, client_order) and never to a channel that is warming up.
-- The reassignment trigger of 0023 reads this view by name, so it picks the rule up as well.
DROP VIEW eligible_variant_accounts;
CREATE VIEW eligible_variant_accounts AS
 SELECT v.id AS variant_id, pa.id AS account_id
 FROM variants v JOIN platform_accounts pa ON pa.brand_id=v.brand_id
 WHERE (pa.region_code IS NULL OR EXISTS (SELECT 1 FROM region_policies rp
           WHERE rp.region_code=pa.region_code AND rp.enabled=1))
   AND (v.recipe_id!='topic_autopilot' OR pa.region_code IS NULL
        OR (pa.lock_format_sec IS NULL AND pa.allocation_mode='auto')
        OR coalesce(pa.lock_format_sec,pa.format_sec)=CASE v.duration_preset WHEN 'rewards_70s' THEN 70 ELSE 40 END)
   AND (v.geo_targets IS NULL OR pa.id IN (SELECT value FROM json_each(v.geo_targets)))
   AND (v.cta_applied=0 OR (pa.base_mission IN ('own_product','client_order') AND pa.mission!='warmup'));
