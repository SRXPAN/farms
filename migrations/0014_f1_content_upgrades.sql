-- F1+M2: cross-brand perceptual shot hashes, feed auto-draft policy, and VAD/overlay media toggles.

ALTER TABLE topic_shots ADD COLUMN dhash TEXT NOT NULL DEFAULT '';
ALTER TABLE topic_shots ADD COLUMN phash TEXT NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS idx_topic_shots_dhash ON topic_shots(dhash) WHERE dhash != '';
CREATE INDEX IF NOT EXISTS idx_topic_shots_phash ON topic_shots(phash) WHERE phash != '';

ALTER TABLE brand_feeds ADD COLUMN auto_draft INTEGER NOT NULL DEFAULT 1 CHECK (auto_draft IN (0, 1));

ALTER TABLE brands ADD COLUMN vad_trim_enabled INTEGER NOT NULL DEFAULT 1 CHECK (vad_trim_enabled IN (0, 1));
ALTER TABLE brands ADD COLUMN music_enabled INTEGER NOT NULL DEFAULT 1 CHECK (music_enabled IN (0, 1));
ALTER TABLE brands ADD COLUMN memes_enabled INTEGER NOT NULL DEFAULT 1 CHECK (memes_enabled IN (0, 1));
ALTER TABLE brands ADD COLUMN overlays_enabled INTEGER NOT NULL DEFAULT 1 CHECK (overlays_enabled IN (0, 1));
