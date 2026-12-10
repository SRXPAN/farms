-- Phase 2.7 Topic-First Autopilot: topics, used-angle memory, reusable clean shot pool

CREATE TABLE IF NOT EXISTS topics (
    id               TEXT PRIMARY KEY,
    brand_id         TEXT NOT NULL REFERENCES brands(id) ON DELETE RESTRICT,
    query            TEXT NOT NULL,
    search_modifiers TEXT NOT NULL DEFAULT '[]',
    language         TEXT NOT NULL,
    status           TEXT NOT NULL DEFAULT 'NEW' CHECK (status IN ('NEW', 'SCOUTING', 'READY', 'FAILED')),
    error_reason     TEXT,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    UNIQUE (brand_id, query)
);

CREATE TABLE IF NOT EXISTS topic_angles (
    id           TEXT PRIMARY KEY,
    topic_id     TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    angle_title  TEXT NOT NULL,
    hook_summary TEXT NOT NULL DEFAULT '',
    variant_id   TEXT,
    used_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS topic_shots (
    id           TEXT PRIMARY KEY,
    topic_id     TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
    source_url   TEXT NOT NULL,
    source_title TEXT NOT NULL DEFAULT '',
    file_path    TEXT NOT NULL,
    thumb_path   TEXT NOT NULL,
    duration_ms  INTEGER NOT NULL CHECK (duration_ms > 0),
    visual_tags  TEXT NOT NULL DEFAULT '[]',
    is_clean     INTEGER CHECK (is_clean IN (0, 1)),
    manual       INTEGER NOT NULL DEFAULT 0 CHECK (manual IN (0, 1)),
    last_used_at TEXT,
    usage_count  INTEGER NOT NULL DEFAULT 0 CHECK (usage_count >= 0),
    created_at   TEXT NOT NULL,
    UNIQUE (topic_id, file_path)
);

CREATE INDEX IF NOT EXISTS idx_topic_shots_topic ON topic_shots(topic_id, is_clean);
CREATE INDEX IF NOT EXISTS idx_topic_angles_topic ON topic_angles(topic_id, used_at);
