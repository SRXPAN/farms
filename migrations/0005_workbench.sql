-- Phase 5 Workbench stores Studio visibility and explicit storyboard drafts.
ALTER TABLE publications ADD COLUMN studio_visibility TEXT
 CHECK(studio_visibility IN ('private','unlisted','public','draft'));
CREATE INDEX publication_calendar ON publications(scheduled_at,id);
CREATE INDEX angle_by_variant ON topic_angles(variant_id);
-- Operator drafts stay out of all automatic render passes until explicitly submitted.
ALTER TABLE variants ADD COLUMN storyboard_hold INTEGER NOT NULL DEFAULT 0 CHECK(storyboard_hold IN (0,1));
