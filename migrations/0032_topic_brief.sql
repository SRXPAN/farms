-- 0032_topic_brief.sql: editorial focus / angle brief per topic for storyboard generation.
ALTER TABLE topics ADD COLUMN angle_brief TEXT NOT NULL DEFAULT '';
