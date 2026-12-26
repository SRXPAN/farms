-- On-screen host of a brand. 'auto' gives every brand its own character and colour, '' switches it off,
-- 'file:<name>' is an image from data/assets/mascots.
ALTER TABLE studio_brand_settings ADD COLUMN mascot TEXT NOT NULL DEFAULT 'auto';
ALTER TABLE studio_brand_settings ADD COLUMN mascot_hue INTEGER NOT NULL DEFAULT 0 CHECK (mascot_hue BETWEEN 0 AND 359);
ALTER TABLE studio_brand_settings ADD COLUMN mascot_size_pct INTEGER NOT NULL DEFAULT 38 CHECK (mascot_size_pct BETWEEN 20 AND 45);
ALTER TABLE studio_brand_settings ADD COLUMN mascot_side TEXT NOT NULL DEFAULT 'left' CHECK (mascot_side IN ('left','right'));
-- Pace: a shot longer than this gets punch-in cuts, 0 keeps whole shots.
ALTER TABLE studio_brand_settings ADD COLUMN pace_sec REAL NOT NULL DEFAULT 2.8 CHECK (pace_sec = 0 OR pace_sec BETWEEN 1.5 AND 6);
-- Colour of numbers and key words in the captions, '' keeps one colour.
ALTER TABLE studio_brand_settings ADD COLUMN sub_key_color TEXT NOT NULL DEFAULT '#FFB020';
ALTER TABLE studio_brand_settings ADD COLUMN auto_sfx INTEGER NOT NULL DEFAULT 1 CHECK (auto_sfx IN (0,1));
-- A deleted donor video must not be produced again from the same clip on the next pass.
CREATE TABLE removed_videos (
 clip_id TEXT NOT NULL REFERENCES source_clips(id) ON DELETE CASCADE,
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 removed_at TEXT NOT NULL,
 PRIMARY KEY (clip_id, brand_id)
);
