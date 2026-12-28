-- 0049_ux_exports_and_review.sql: persistent export history, review notes/bookmarks, and producer time history (UX3, UX7/F11).
-- Additive only. Safe to apply on top of 0048_cloud_art.sql.

CREATE TABLE IF NOT EXISTS variant_exports (
    variant_id  TEXT NOT NULL,
    brand_id    TEXT NOT NULL,
    revision    TEXT NOT NULL,
    saved_path  TEXT NOT NULL,
    folder_path TEXT NOT NULL,
    mp4_sha256  TEXT NOT NULL DEFAULT '',
    files_json  TEXT NOT NULL DEFAULT '[]',
    exported_at TEXT NOT NULL,
    PRIMARY KEY (variant_id, revision)
);
CREATE INDEX IF NOT EXISTS idx_variant_exports_brand_time ON variant_exports(brand_id, exported_at DESC);

CREATE TABLE IF NOT EXISTS variant_review_notes (
    brand_id       TEXT NOT NULL,
    variant_id     TEXT NOT NULL,
    revision       TEXT NOT NULL,
    cues_json      TEXT NOT NULL DEFAULT '[]',
    bookmarks_json TEXT NOT NULL DEFAULT '[]',
    checks_json    TEXT NOT NULL DEFAULT '[]',
    updated_at     TEXT NOT NULL,
    PRIMARY KEY (brand_id, variant_id, revision)
);
CREATE INDEX IF NOT EXISTS idx_variant_review_notes_variant ON variant_review_notes(variant_id, updated_at DESC);

CREATE TABLE IF NOT EXISTS producer_time_history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    brand_id    TEXT NOT NULL,
    week        TEXT NOT NULL,
    minutes     INTEGER,
    recorded_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_producer_time_history_lookup ON producer_time_history(brand_id, week, recorded_at DESC, id DESC);
