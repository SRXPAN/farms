-- Wave U2: extended Node Studio production controls for Scout, Script, TTS and shot hook pinning.
-- Defaults preserve existing pipeline behavior for every untouched brand.

ALTER TABLE studio_brand_settings ADD COLUMN min_scene_sec REAL NOT NULL DEFAULT 1.5 CHECK (min_scene_sec BETWEEN 0.5 AND 5.0);
ALTER TABLE studio_brand_settings ADD COLUMN filter_black INTEGER NOT NULL DEFAULT 1 CHECK (filter_black IN (0, 1));
ALTER TABLE studio_brand_settings ADD COLUMN vision_frames INTEGER NOT NULL DEFAULT 3 CHECK (vision_frames IN (1, 2, 3));
ALTER TABLE studio_brand_settings ADD COLUMN tone_preset TEXT NOT NULL DEFAULT 'dynamic_facts' CHECK (tone_preset IN ('dynamic_facts', 'aggressive_hook', 'storytelling', 'top_list'));
ALTER TABLE studio_brand_settings ADD COLUMN custom_instruction TEXT NOT NULL DEFAULT '';
ALTER TABLE studio_brand_settings ADD COLUMN angle_strictness TEXT NOT NULL DEFAULT 'strict' CHECK (angle_strictness IN ('strict', 'balanced', 'free'));
ALTER TABLE studio_brand_settings ADD COLUMN voice_id TEXT NOT NULL DEFAULT '';
ALTER TABLE studio_brand_settings ADD COLUMN vad_keep_pause_ms INTEGER NOT NULL DEFAULT 120 CHECK (vad_keep_pause_ms BETWEEN 80 AND 200);
ALTER TABLE studio_brand_settings ADD COLUMN voice_lufs REAL NOT NULL DEFAULT -14.0 CHECK (voice_lufs BETWEEN -18.0 AND -10.0);

ALTER TABLE topic_shots ADD COLUMN pin_hook INTEGER NOT NULL DEFAULT 0 CHECK (pin_hook IN (0, 1));
