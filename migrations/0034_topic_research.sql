-- Explicit per-topic research policy, replaceable cache and immutable variant evidence.
CREATE TABLE topic_research (
 topic_id TEXT PRIMARY KEY REFERENCES topics(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL,
 settings TEXT NOT NULL,
 cache_key TEXT NOT NULL DEFAULT '',
 report TEXT NOT NULL DEFAULT ''
);
CREATE TABLE variant_research (
 variant_id TEXT PRIMARY KEY REFERENCES variants(id) ON DELETE CASCADE,
 evidence TEXT NOT NULL
);
CREATE INDEX research_brand_items ON feed_items(brand_id, created_at DESC);
