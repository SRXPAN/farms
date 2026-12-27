-- How a brand speaks: corrections of names, the voice of the guest in a dialogue, line by line or whole narration,
-- tempo and pauses by the role of a scene, and an optional control transcription of the finished voice.
ALTER TABLE studio_brand_settings ADD COLUMN pronunciation TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(pronunciation));
ALTER TABLE studio_brand_settings ADD COLUMN guest_voice_id TEXT NOT NULL DEFAULT '';
ALTER TABLE studio_brand_settings ADD COLUMN voice_mode TEXT NOT NULL DEFAULT 'auto' CHECK (voice_mode IN ('auto','lines','whole'));
ALTER TABLE studio_brand_settings ADD COLUMN voice_roles INTEGER NOT NULL DEFAULT 1 CHECK (voice_roles IN (0,1));
ALTER TABLE studio_brand_settings ADD COLUMN voice_check INTEGER NOT NULL DEFAULT 0 CHECK (voice_check IN (0,1));
