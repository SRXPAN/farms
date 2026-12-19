-- Wave U3: extended Node Studio controls for Render (subtitles/camera/encoder), QC thresholds and Shadowban Shield.
-- All defaults match existing pipeline behavior for untouched brands.

ALTER TABLE studio_brand_settings ADD COLUMN sub_font TEXT NOT NULL DEFAULT 'Montserrat-Bold';
ALTER TABLE studio_brand_settings ADD COLUMN sub_size INTEGER NOT NULL DEFAULT 64 CHECK (sub_size BETWEEN 36 AND 96);
ALTER TABLE studio_brand_settings ADD COLUMN sub_color TEXT NOT NULL DEFAULT '#2EC4C4';
ALTER TABLE studio_brand_settings ADD COLUMN sub_outline INTEGER NOT NULL DEFAULT 4 CHECK (sub_outline BETWEEN 0 AND 8);
ALTER TABLE studio_brand_settings ADD COLUMN sub_pos_pct INTEGER NOT NULL DEFAULT 28 CHECK (sub_pos_pct BETWEEN 15 AND 50);
ALTER TABLE studio_brand_settings ADD COLUMN camera_motion TEXT NOT NULL DEFAULT 'mix' CHECK (camera_motion IN ('zoom_in', 'zoom_out', 'pan', 'mix'));
ALTER TABLE studio_brand_settings ADD COLUMN yunet_crop INTEGER NOT NULL DEFAULT 1 CHECK (yunet_crop IN (0, 1));
ALTER TABLE studio_brand_settings ADD COLUMN duck_db INTEGER NOT NULL DEFAULT -12 CHECK (duck_db BETWEEN -24 AND -4);
ALTER TABLE studio_brand_settings ADD COLUMN sfx_freq_pct INTEGER NOT NULL DEFAULT 40 CHECK (sfx_freq_pct BETWEEN 0 AND 100);
ALTER TABLE studio_brand_settings ADD COLUMN render_encoder TEXT NOT NULL DEFAULT 'auto' CHECK (render_encoder IN ('auto', 'h264_amf', 'libx264'));

ALTER TABLE studio_brand_settings ADD COLUMN qc_black_start_sec REAL NOT NULL DEFAULT 0.45 CHECK (qc_black_start_sec BETWEEN 0.1 AND 2.0);
ALTER TABLE studio_brand_settings ADD COLUMN qc_freeze_sec REAL NOT NULL DEFAULT 1.0 CHECK (qc_freeze_sec BETWEEN 0.5 AND 3.0);
ALTER TABLE studio_brand_settings ADD COLUMN qc_lufs_min REAL NOT NULL DEFAULT -24.0 CHECK (qc_lufs_min BETWEEN -36.0 AND -12.0);
ALTER TABLE studio_brand_settings ADD COLUMN qc_lufs_max REAL NOT NULL DEFAULT -9.0 CHECK (qc_lufs_max BETWEEN -18.0 AND -3.0);
ALTER TABLE studio_brand_settings ADD COLUMN qc_av_sync_ms INTEGER NOT NULL DEFAULT 120 CHECK (qc_av_sync_ms BETWEEN 40 AND 400);
ALTER TABLE studio_brand_settings ADD COLUMN qc_dur_min_sec INTEGER NOT NULL DEFAULT 15 CHECK (qc_dur_min_sec BETWEEN 5 AND 60);
ALTER TABLE studio_brand_settings ADD COLUMN qc_dur_max_sec INTEGER NOT NULL DEFAULT 90 CHECK (qc_dur_max_sec BETWEEN 20 AND 180);

ALTER TABLE studio_brand_settings ADD COLUMN shield_min_views INTEGER NOT NULL DEFAULT 50 CHECK (shield_min_views BETWEEN 5 AND 500);
