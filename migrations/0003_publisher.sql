-- Browser settings contain references only. Reuse profile_dir from 0001.
ALTER TABLE platform_accounts ADD COLUMN publish_mode TEXT NOT NULL DEFAULT 'manual_outbox'
 CHECK(publish_mode IN ('manual_outbox','camoufox'));
ALTER TABLE platform_accounts ADD COLUMN proxy_env_key TEXT NOT NULL DEFAULT ''
 CHECK(proxy_env_key='' OR (proxy_env_key GLOB 'PROXY_?*' AND proxy_env_key NOT GLOB '*[^A-Z0-9_]*'));
ALTER TABLE platform_accounts ADD COLUMN default_visibility TEXT NOT NULL DEFAULT 'private'
 CHECK(default_visibility IN ('private','unlisted','draft','public'));
ALTER TABLE platform_accounts ADD COLUMN session_status TEXT NOT NULL DEFAULT 'NEEDS_LOGIN'
 CHECK(session_status IN ('NEEDS_LOGIN','ACTIVE','ACTION_REQUIRED','PAUSED'));
ALTER TABLE platform_accounts ADD COLUMN last_error_screenshot TEXT NOT NULL DEFAULT '';
UPDATE platform_accounts SET profile_dir='data/profiles/'||id WHERE profile_dir='';
CREATE TRIGGER publisher_profile AFTER INSERT ON platform_accounts WHEN NEW.profile_dir=''
BEGIN UPDATE platform_accounts SET profile_dir='data/profiles/'||NEW.id WHERE id=NEW.id; END;
CREATE TRIGGER publisher_pause AFTER UPDATE OF account_status ON platform_accounts
WHEN NEW.account_status!=OLD.account_status
BEGIN
 UPDATE platform_accounts SET session_status=CASE WHEN NEW.account_status='ACTIVE' THEN 'NEEDS_LOGIN' ELSE 'PAUSED' END WHERE id=NEW.id;
END;

-- SQLite requires a rebuild to extend the status CHECK. The migration runs inside WithWriteTx.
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
    status               TEXT NOT NULL DEFAULT 'SCHEDULED' CHECK (status IN ('SCHEDULED', 'PUBLISHING', 'ACTION_REQUIRED', 'DRAFT_UPLOADED', 'EXPORTED', 'PUBLISHED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE', 'SUPERSEDED')),
    retry_count          INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at        TEXT,
    worker_boot_id       TEXT,
    locked_at            TEXT,
    error_code           TEXT,
    error_reason         TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);

INSERT INTO publications SELECT * FROM publications_old;
DROP TABLE publications_old;
CREATE UNIQUE INDEX idx_publications_active_variant_platform ON publications(variant_id,platform) WHERE status!='SUPERSEDED';
CREATE INDEX idx_publications_poll ON publications(status,scheduled_at,next_retry_at);
CREATE INDEX idx_publications_account ON publications(account_id,status);
