-- GeoROI: regional publishing policies, per-channel locks, delivery targets and the allocation ledger.
CREATE TABLE region_policies (
    region_code TEXT PRIMARY KEY CHECK(length(region_code)=2 AND region_code=upper(region_code)),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
    mode TEXT NOT NULL DEFAULT 'auto' CHECK(mode IN ('auto','manual')),
    manual_weight_pct INTEGER NOT NULL DEFAULT 25 CHECK(manual_weight_pct BETWEEN 0 AND 100),
    min_daily_posts INTEGER NOT NULL DEFAULT 1 CHECK(min_daily_posts BETWEEN 1 AND 20),
    max_daily_posts INTEGER NOT NULL DEFAULT 6 CHECK(max_daily_posts BETWEEN min_daily_posts AND 20),
    default_tiktok_format INTEGER NOT NULL DEFAULT 70 CHECK(default_tiktok_format IN (40,70)),
    default_shorts_format INTEGER NOT NULL DEFAULT 40 CHECK(default_shorts_format IN (40,70)),
    auto_replicate_from TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(auto_replicate_from) AND json_type(auto_replicate_from)='array'),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now'))
);
INSERT INTO region_policies(region_code, auto_replicate_from) VALUES
 ('US','["DE","FR"]'), ('UK','["DE","FR"]'), ('DE','["US","UK"]'), ('FR','["US","UK"]');

-- A NULL lock means the field is free. The lock itself is its operator-specified value.
ALTER TABLE platform_accounts ADD COLUMN allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK(allocation_mode IN ('auto','manual'));
ALTER TABLE platform_accounts ADD COLUMN lock_daily_limit INTEGER CHECK(lock_daily_limit BETWEEN 1 AND 20);
ALTER TABLE platform_accounts ADD COLUMN lock_format_sec INTEGER CHECK(lock_format_sec IN (40,70));
ALTER TABLE platform_accounts ADD COLUMN region_code TEXT REFERENCES region_policies(region_code);
ALTER TABLE platform_accounts ADD COLUMN format_sec INTEGER CHECK(format_sec IN (40,70));
ALTER TABLE platform_accounts ADD COLUMN quota_changed_at TEXT;
CREATE INDEX accounts_geo ON platform_accounts(region_code,platform,account_status);

-- Resolve only supported markets, never infer US from an unknown locale. GB is an alias for UK.
CREATE VIEW account_market AS
 SELECT a.id, r.region_code, CASE a.platform WHEN 'tiktok' THEN r.default_tiktok_format ELSE r.default_shorts_format END seconds
 FROM platform_accounts a JOIN brands b ON b.id=a.brand_id
 JOIN region_policies r ON r.region_code=coalesce(a.region_code,CASE upper(trim(b.market_country))
   WHEN 'GB' THEN 'UK' ELSE upper(trim(b.market_country)) END)
 WHERE a.platform IN ('youtube','tiktok');
UPDATE platform_accounts AS a SET (region_code,format_sec)=
 (SELECT region_code,seconds FROM account_market m WHERE m.id=a.id)
 WHERE platform IN ('youtube','tiktok');
CREATE TRIGGER geo_account_insert AFTER INSERT ON platform_accounts
 WHEN NEW.platform IN ('youtube','tiktok') BEGIN
 UPDATE platform_accounts SET (region_code,format_sec)=
  (SELECT region_code,coalesce(NEW.lock_format_sec,NEW.format_sec,seconds) FROM account_market WHERE id=NEW.id)
 WHERE id=NEW.id AND EXISTS (SELECT 1 FROM account_market WHERE id=NEW.id);
END;
-- Also remember a deliberate edit from a legacy limits form. Repeated saves do not reset the clock.
CREATE TRIGGER geo_limit_clock AFTER UPDATE OF max_posts_per_day ON platform_accounts
 WHEN OLD.max_posts_per_day!=NEW.max_posts_per_day BEGIN
 UPDATE platform_accounts SET quota_changed_at=NEW.updated_at,
  lock_daily_limit=CASE WHEN NEW.lock_daily_limit IS NOT NULL THEN NEW.max_posts_per_day END
 WHERE id=NEW.id;
END;

CREATE TABLE allocator_runs (
    id INTEGER PRIMARY KEY,
    date TEXT NOT NULL,
    account_id TEXT NOT NULL,
    region_code TEXT NOT NULL,
    platform TEXT NOT NULL CHECK(platform IN ('youtube','tiktok')),
    profit_score REAL,
    old_limit INTEGER NOT NULL,
    new_limit INTEGER NOT NULL,
    recommended_limit INTEGER NOT NULL,
    old_format_sec INTEGER NOT NULL,
    format_sec INTEGER NOT NULL CHECK(format_sec IN (40,70)),
    recommended_format_sec INTEGER NOT NULL CHECK(recommended_format_sec IN (40,70)),
    replication_slots INTEGER NOT NULL DEFAULT 0 CHECK(replication_slots>=0 AND replication_slots<=new_limit),
    reason TEXT NOT NULL,
    overridden_by_manual INTEGER NOT NULL CHECK(overridden_by_manual IN (0,1))
);
CREATE INDEX allocator_history ON allocator_runs(account_id,date DESC,id DESC);
CREATE INDEX allocator_recent ON allocator_runs(date DESC,id DESC);

-- NULL preserves the legacy fanout of existing and donor videos. A routed topic gets a stable
-- set of destinations, so a 40s and a 70s release of one brand cannot be posted to each other.
ALTER TABLE variants ADD COLUMN geo_targets TEXT CHECK(geo_targets IS NULL OR (json_valid(geo_targets) AND json_type(geo_targets)='array'));
ALTER TABLE variants ADD COLUMN geo_source_publication TEXT REFERENCES publications(id);
CREATE UNIQUE INDEX geo_clone_once ON variants(geo_source_publication,brand_id) WHERE geo_source_publication IS NOT NULL;
CREATE INDEX geo_slots ON variants(created_at,brand_id) WHERE geo_source_publication IS NOT NULL;
