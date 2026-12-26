-- 0033_source_settings.sql: how a brand checks its feeds and donors, plus feeds added by their own address.
-- NULL means «not chosen»: feeds and donors then keep their own interval, imports keep the limit of .env.
CREATE TABLE IF NOT EXISTS source_settings (
    brand_id         TEXT PRIMARY KEY REFERENCES brands(id) ON DELETE CASCADE,
    poll_every_min   INTEGER CHECK (poll_every_min IN (0, 180, 360, 1440)),
    max_donor_min    INTEGER CHECK (max_donor_min IN (0, 15, 30, 60)),
    auto_process_new INTEGER NOT NULL DEFAULT 1 CHECK (auto_process_new IN (0, 1)),
    updated_at       TEXT NOT NULL
);

-- The CHECK of brand_feeds.provider cannot be widened in place. A feed with its own address is stored
-- as the RSS provider with custom=1 and the address in target. The core reads it as «custom_rss».
ALTER TABLE brand_feeds ADD COLUMN custom INTEGER NOT NULL DEFAULT 0 CHECK (custom IN (0, 1));
