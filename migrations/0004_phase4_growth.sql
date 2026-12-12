-- Phase 4: optional topic generation, channel discovery, analytics and account health.
CREATE TABLE source_channels (
 id TEXT PRIMARY KEY, brand_id TEXT NOT NULL REFERENCES brands(id),
 platform TEXT NOT NULL CHECK(platform IN ('youtube','tiktok')),
 channel_url TEXT NOT NULL, poll_interval_min INTEGER NOT NULL DEFAULT 60 CHECK(poll_interval_min BETWEEN 5 AND 10080),
 last_polled_at TEXT, status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('ACTIVE','PAUSED')),
 UNIQUE (brand_id,platform,channel_url)
);
ALTER TABLE topics ADD COLUMN autopilot_enabled INTEGER NOT NULL DEFAULT 0 CHECK(autopilot_enabled IN (0,1));
ALTER TABLE topics ADD COLUMN posts_per_day INTEGER NOT NULL DEFAULT 1 CHECK(posts_per_day BETWEEN 1 AND 20);
ALTER TABLE topics ADD COLUMN min_clean_shots INTEGER NOT NULL DEFAULT 8 CHECK(min_clean_shots BETWEEN 1 AND 500);
ALTER TABLE topics ADD COLUMN last_run_at TEXT;
CREATE TABLE publication_metrics (
 id INTEGER PRIMARY KEY, publication_id TEXT NOT NULL REFERENCES publications(id),
 views INTEGER CHECK(views>=0), likes INTEGER CHECK(likes>=0), comments INTEGER CHECK(comments>=0),
 clicks INTEGER NOT NULL DEFAULT 0 CHECK(clicks>=0), collected_at TEXT NOT NULL
);
CREATE INDEX metrics_history ON publication_metrics(publication_id,collected_at DESC,id DESC);
ALTER TABLE publications ADD COLUMN metrics_checked_at TEXT;
ALTER TABLE platform_accounts ADD COLUMN health_status TEXT NOT NULL DEFAULT 'HEALTHY'
 CHECK(health_status IN ('HEALTHY','SHADOWBAN_SUSPECTED','COOLDOWN'));
ALTER TABLE platform_accounts ADD COLUMN zero_view_streak INTEGER NOT NULL DEFAULT 0;
-- Separate from the operator pause (registry.cooldown_until).
ALTER TABLE platform_accounts ADD COLUMN shield_until TEXT;
ALTER TABLE platform_accounts ADD COLUMN shield_reset_at TEXT;
