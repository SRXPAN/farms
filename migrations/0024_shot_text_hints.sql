-- Optional local evidence, independent of Gemini's verdict and any human override.
-- NULL means never examined, including pre-upgrade and unreadable frames.
ALTER TABLE topic_shots ADD COLUMN text_hint_json TEXT
 CHECK(text_hint_json IS NULL OR (json_valid(text_hint_json) AND json_type(text_hint_json)='object'));
