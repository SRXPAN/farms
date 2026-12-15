-- Rebuild the parent and dependent history inside the migration transaction.
-- CANCELLED remains unique per variant/platform so a later tick cannot recreate it.
CREATE TEMP TABLE saved_metrics AS SELECT * FROM publication_metrics;
DROP TABLE publication_metrics;
ALTER TABLE publications RENAME TO publications_old;
CREATE TABLE IF NOT EXISTS publications (
    id                   TEXT PRIMARY KEY,
    variant_id           TEXT NOT NULL REFERENCES variants(id) ON DELETE RESTRICT,
    account_id           TEXT NOT NULL REFERENCES platform_accounts(id) ON DELETE RESTRICT,
    platform             TEXT NOT NULL CHECK (platform IN ('youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x')),
    caption_text         TEXT NOT NULL DEFAULT '',
    commit_point_reached INTEGER NOT NULL DEFAULT 0 CHECK (commit_point_reached IN (0, 1)),
    scheduled_at         TEXT NOT NULL,
    published_at         TEXT,
    external_post_id     TEXT,
    post_url             TEXT,
    redirect_slug        TEXT UNIQUE,
    status               TEXT NOT NULL DEFAULT 'SCHEDULED' CHECK (status IN ('SCHEDULED', 'PUBLISHING', 'ACTION_REQUIRED', 'DRAFT_UPLOADED', 'EXPORTED', 'PUBLISHED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE', 'SUPERSEDED', 'CANCELLED')),
    retry_count          INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at        TEXT,
    worker_boot_id       TEXT,
    locked_at            TEXT,
    error_code           TEXT,
    error_reason         TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL,
    metrics_checked_at   TEXT,
    studio_visibility    TEXT CHECK(studio_visibility IN ('private','unlisted','public','draft'))
);
INSERT INTO publications SELECT * FROM publications_old;
DROP TABLE publications_old;
CREATE UNIQUE INDEX idx_publications_active_variant_platform ON publications(variant_id,platform) WHERE status!='SUPERSEDED';
CREATE INDEX idx_publications_poll ON publications(status,scheduled_at,next_retry_at);
CREATE INDEX idx_publications_account ON publications(account_id,status);
CREATE INDEX publication_calendar ON publications(scheduled_at,id);
CREATE TABLE publication_metrics (
 id INTEGER PRIMARY KEY, publication_id TEXT NOT NULL REFERENCES publications(id),
 views INTEGER CHECK(views>=0), likes INTEGER CHECK(likes>=0), comments INTEGER CHECK(comments>=0),
 clicks INTEGER NOT NULL DEFAULT 0 CHECK(clicks>=0), collected_at TEXT NOT NULL
);
CREATE INDEX metrics_history ON publication_metrics(publication_id,collected_at DESC,id DESC);
INSERT INTO publication_metrics SELECT * FROM saved_metrics;
DROP TABLE saved_metrics;
ALTER TABLE variants ADD COLUMN render_manifest TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(render_manifest));
