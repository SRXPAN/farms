-- How the videos of a brand are shown: footage, the drawn host, both, or the choice by the genre of the story.
ALTER TABLE studio_brand_settings ADD COLUMN show_style TEXT NOT NULL DEFAULT 'auto' CHECK (show_style IN ('auto','shots','host','mixed'));
