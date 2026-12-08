-- Initial Phase 1 core schema (8 tables, partial unique indexes, poller indexes)

CREATE TABLE IF NOT EXISTS proxies (
    id               TEXT PRIMARY KEY,
    label            TEXT NOT NULL,
    kind             TEXT NOT NULL CHECK (kind IN ('mobile', 'residential', 'datacenter')),
    protocol         TEXT NOT NULL CHECK (protocol IN ('socks5', 'http')),
    secret_ref       TEXT NOT NULL,
    rotation_url_ref TEXT,
    geo_country      TEXT NOT NULL DEFAULT '',
    max_accounts     INTEGER NOT NULL DEFAULT 3 CHECK (max_accounts > 0),
    status           TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'DOWN', 'DISABLED')),
    last_ip          TEXT,
    recent_ips_json  TEXT NOT NULL DEFAULT '[]',
    last_checked_at  TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS brands (
    id              TEXT PRIMARY KEY,
    slug            TEXT NOT NULL UNIQUE,
    name            TEXT NOT NULL,
    niche           TEXT NOT NULL,
    language        TEXT NOT NULL,
    market_country  TEXT NOT NULL,
    target_timezone TEXT NOT NULL DEFAULT 'UTC',
    persona_prompt  TEXT NOT NULL DEFAULT '',
    voice_id        TEXT NOT NULL DEFAULT '',
    template_id     TEXT NOT NULL DEFAULT 'default',
    offer_url       TEXT NOT NULL DEFAULT '',
    utm_campaign    TEXT NOT NULL DEFAULT '',
    cta_text        TEXT NOT NULL DEFAULT '',
    auto_approve    INTEGER NOT NULL DEFAULT 0 CHECK (auto_approve IN (0, 1)),
    status          TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'PAUSED', 'ARCHIVED')),
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS platform_accounts (
    id                   TEXT PRIMARY KEY,
    brand_id             TEXT NOT NULL REFERENCES brands(id) ON DELETE RESTRICT,
    platform             TEXT NOT NULL CHECK (platform IN ('youtube', 'tiktok', 'instagram', 'facebook', 'threads', 'x')),
    handle               TEXT NOT NULL,
    execution_mode       TEXT NOT NULL CHECK (execution_mode IN ('manual_outbox', 'browser', 'android', 'official_api')),
    proxy_id             TEXT REFERENCES proxies(id) ON DELETE SET NULL,
    adb_serial           TEXT,
    profile_dir          TEXT NOT NULL DEFAULT '',
    account_status       TEXT NOT NULL DEFAULT 'NEW' CHECK (account_status IN ('NEW', 'WARMING_UP', 'ACTIVE', 'COOLDOWN', 'NEEDS_HUMAN', 'BANNED')),
    warmup_started_at    TEXT,
    warmup_days          INTEGER NOT NULL DEFAULT 4 CHECK (warmup_days >= 0),
    cooldown_until       TEXT,
    max_posts_per_day    INTEGER NOT NULL DEFAULT 2 CHECK (max_posts_per_day > 0),
    posting_window_start TEXT NOT NULL DEFAULT '09:00',
    posting_window_end   TEXT NOT NULL DEFAULT '21:00',
    cta_mode             TEXT NOT NULL DEFAULT 'none' CHECK (cta_mode IN ('bio_link', 'dm_keyword', 'search_phrase', 'pinned_comment', 'link_sticker', 'none')),
    cta_text_override    TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL,
    UNIQUE(platform, handle)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_platform_accounts_active_brand_platform
    ON platform_accounts(brand_id, platform)
    WHERE account_status != 'BANNED';

CREATE TABLE IF NOT EXISTS sources (
    id              TEXT PRIMARY KEY,
    url             TEXT NOT NULL,
    origin_platform TEXT NOT NULL,
    external_id     TEXT NOT NULL,
    title           TEXT NOT NULL DEFAULT '',
    duration_sec    REAL,
    width           INTEGER,
    height          INTEGER,
    source_type     TEXT,
    triage_json     TEXT NOT NULL DEFAULT '{}',
    viral_score     REAL,
    audio_path      TEXT,
    media_path      TEXT,
    status          TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'DOWNLOADING', 'TRIAGED', 'TRANSCRIBING', 'CLIPPED', 'FAILED', 'QUARANTINE')),
    retry_count     INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at   TEXT,
    worker_boot_id  TEXT,
    locked_at       TEXT,
    error_code      TEXT,
    error_reason    TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    UNIQUE(origin_platform, external_id)
);

CREATE TABLE IF NOT EXISTS source_clips (
    id              TEXT PRIMARY KEY,
    source_id       TEXT NOT NULL REFERENCES sources(id) ON DELETE CASCADE,
    start_ms        INTEGER NOT NULL CHECK (start_ms >= 0),
    end_ms          INTEGER NOT NULL CHECK (end_ms > start_ms),
    recipe_id       TEXT NOT NULL DEFAULT '',
    clip_path       TEXT,
    transcript_path TEXT,
    hook_score      REAL,
    status          TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'CUTTING', 'READY', 'FAILED', 'QUARANTINE')),
    retry_count     INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at   TEXT,
    worker_boot_id  TEXT,
    locked_at       TEXT,
    error_code      TEXT,
    error_reason    TEXT,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    UNIQUE(source_id, start_ms, end_ms)
);

CREATE TABLE IF NOT EXISTS variants (
    id               TEXT PRIMARY KEY,
    clip_id          TEXT NOT NULL REFERENCES source_clips(id) ON DELETE CASCADE,
    brand_id         TEXT NOT NULL REFERENCES brands(id) ON DELETE RESTRICT,
    recipe_id        TEXT NOT NULL,
    language         TEXT NOT NULL,
    hook_type        TEXT NOT NULL DEFAULT '',
    voice_id         TEXT NOT NULL DEFAULT '',
    template_id      TEXT NOT NULL DEFAULT 'default',
    script_json      TEXT NOT NULL DEFAULT '{}',
    tts_duration_sec REAL,
    video_path       TEXT,
    cover_path       TEXT,
    duration_sec     REAL,
    status           TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'MUTATING', 'MUTATED', 'RENDERING', 'RENDERED', 'VALIDATING', 'REVIEW_BUFFER', 'READY', 'FAILED', 'QUARANTINE')),
    retry_count      INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at    TEXT,
    worker_boot_id   TEXT,
    locked_at        TEXT,
    error_code       TEXT,
    error_reason     TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    UNIQUE(clip_id, brand_id)
);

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
    status               TEXT NOT NULL DEFAULT 'SCHEDULED' CHECK (status IN ('SCHEDULED', 'PUBLISHING', 'EXPORTED', 'PUBLISHED', 'FAILED', 'NEEDS_HUMAN', 'QUARANTINE', 'SUPERSEDED')),
    retry_count          INTEGER NOT NULL DEFAULT 0 CHECK (retry_count >= 0),
    next_retry_at        TEXT,
    worker_boot_id       TEXT,
    locked_at            TEXT,
    error_code           TEXT,
    error_reason         TEXT,
    created_at           TEXT NOT NULL,
    updated_at           TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_publications_active_variant_platform
    ON publications(variant_id, platform)
    WHERE status != 'SUPERSEDED';

CREATE TABLE IF NOT EXISTS pipeline_events (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id        TEXT NOT NULL,
    node_id       TEXT NOT NULL DEFAULT '',
    item_id       TEXT NOT NULL DEFAULT '',
    entity_type   TEXT NOT NULL DEFAULT '' CHECK (entity_type IN ('', 'source', 'clip', 'variant', 'publication')),
    entity_id     TEXT NOT NULL DEFAULT '',
    stage         TEXT NOT NULL CHECK (stage IN ('ingestion', 'mutator', 'renderer', 'publisher', 'analytics')),
    brand_id      TEXT,
    status        TEXT NOT NULL CHECK (status IN ('IDLE', 'RUNNING', 'DONE', 'NEEDS_HUMAN', 'FAILED')),
    progress_pct  REAL NOT NULL DEFAULT 0 CHECK (progress_pct >= 0 AND progress_pct <= 100),
    step_label    TEXT NOT NULL DEFAULT '',
    artifact_path TEXT,
    created_at    TEXT NOT NULL
);

-- Indexes for poller queries, foreign-key lookups, and TTL pruning
CREATE INDEX IF NOT EXISTS idx_sources_poll ON sources(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_source_clips_poll ON source_clips(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_source_clips_source ON source_clips(source_id);
CREATE INDEX IF NOT EXISTS idx_variants_poll ON variants(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_variants_brand ON variants(brand_id);
CREATE INDEX IF NOT EXISTS idx_publications_poll ON publications(status, scheduled_at, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_publications_account ON publications(account_id, status);
CREATE INDEX IF NOT EXISTS idx_pipeline_events_job ON pipeline_events(job_id, id);
CREATE INDEX IF NOT EXISTS idx_pipeline_events_created ON pipeline_events(created_at);
