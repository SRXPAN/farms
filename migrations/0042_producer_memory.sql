-- Owner notes belong to an existing topic. A series joins topics only inside a brand.
CREATE TABLE producer_memory (
 topic_id TEXT PRIMARY KEY REFERENCES topics(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL CHECK(revision>0),
 rubric TEXT NOT NULL,
 series TEXT NOT NULL,
 series_key TEXT NOT NULL,
 promise TEXT NOT NULL,
 rejected TEXT NOT NULL CHECK(json_valid(rejected) AND json_type(rejected)='array')
);
CREATE INDEX producer_memory_series ON producer_memory(series_key) WHERE series_key!='';
