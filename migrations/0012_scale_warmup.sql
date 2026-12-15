-- W4: multi-account per brand/platform, persistent runtime state, independent stage leases, and Meta container state.

DROP INDEX IF EXISTS idx_platform_accounts_active_brand_platform;

DROP INDEX IF EXISTS idx_publications_active_variant_platform;
CREATE UNIQUE INDEX IF NOT EXISTS idx_publications_active_variant_account
    ON publications(variant_id, account_id)
    WHERE status != 'SUPERSEDED';

CREATE TABLE IF NOT EXISTS runtime_state (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS stage_leases (
    stage        TEXT PRIMARY KEY CHECK (stage IN ('collect', 'produce', 'publish')),
    owner_id     TEXT NOT NULL,
    acquired_at  TEXT NOT NULL,
    heartbeat_at TEXT NOT NULL,
    expires_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS meta_containers (
    publication_id TEXT PRIMARY KEY REFERENCES publications(id) ON DELETE CASCADE,
    container_id   TEXT NOT NULL,
    status         TEXT NOT NULL DEFAULT 'IN_PROGRESS' CHECK (status IN ('IN_PROGRESS', 'FINISHED', 'PUBLISHED', 'ERROR', 'EXPIRED')),
    created_at     TEXT NOT NULL,
    updated_at     TEXT NOT NULL
);
