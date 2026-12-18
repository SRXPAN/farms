-- Node Studio: per-brand production settings and per-account weekly posting hours.
-- Defaults equal the values the pipeline used before, so an untouched brand renders as it did.

CREATE TABLE IF NOT EXISTS studio_brand_settings (
    brand_id         TEXT PRIMARY KEY REFERENCES brands(id) ON DELETE CASCADE,
    shot_min_ms      INTEGER NOT NULL DEFAULT 2000 CHECK (shot_min_ms BETWEEN 1000 AND 4000),
    shot_max_ms      INTEGER NOT NULL DEFAULT 5000 CHECK (shot_max_ms BETWEEN 2000 AND 8000),
    hash_distance    INTEGER NOT NULL DEFAULT 6 CHECK (hash_distance BETWEEN 0 AND 16),
    stock_search     INTEGER NOT NULL DEFAULT 1 CHECK (stock_search IN (0, 1)),
    script_engine    TEXT NOT NULL DEFAULT 'auto' CHECK (script_engine IN ('auto', 'local', 'cloud')),
    tts_engine       TEXT NOT NULL DEFAULT '' CHECK (tts_engine IN ('', 'edge', 'kokoro', 'piper')),
    voice_rate_pct   INTEGER NOT NULL DEFAULT 0 CHECK (voice_rate_pct BETWEEN -20 AND 20),
    vad_pause_ms     INTEGER NOT NULL DEFAULT 300 CHECK (vad_pause_ms BETWEEN 200 AND 500),
    music_volume_pct INTEGER NOT NULL DEFAULT 22 CHECK (music_volume_pct BETWEEN 0 AND 60),
    ducking          INTEGER NOT NULL DEFAULT 1 CHECK (ducking IN (0, 1)),
    preview_video    INTEGER NOT NULL DEFAULT 1 CHECK (preview_video IN (0, 1)),
    preview_voice    INTEGER NOT NULL DEFAULT 1 CHECK (preview_voice IN (0, 1)),
    safe_zone        TEXT NOT NULL DEFAULT '' CHECK (safe_zone IN ('','shorts','tiktok')),
    updated_at       TEXT NOT NULL,
    CHECK (shot_max_ms > shot_min_ms)
);

-- 168 characters, Monday 00h first, in the brand's target timezone. A missing row keeps the
-- posting window of platform_accounts.
CREATE TABLE IF NOT EXISTS account_posting_hours (
    account_id TEXT PRIMARY KEY REFERENCES platform_accounts(id) ON DELETE CASCADE,
    week_mask  TEXT NOT NULL CHECK (length(week_mask) = 168 AND week_mask NOT GLOB '*[^01]*' AND instr(week_mask, '1') > 0),
    updated_at TEXT NOT NULL
);
