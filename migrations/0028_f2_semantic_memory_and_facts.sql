-- Wave 2 (F2): SQLite-backed semantic embeddings (FastEmbed MiniLM CPU) and
-- sanitized primary-source article facts (Trafilatura). Additive only.

CREATE TABLE IF NOT EXISTS semantic_embeddings (
 entity_type TEXT NOT NULL CHECK(entity_type IN ('topic','angle','feed_item','variant')),
 entity_id TEXT NOT NULL,
 brand_id TEXT NOT NULL DEFAULT '',
 language TEXT NOT NULL DEFAULT '',
 text_hash TEXT NOT NULL,
 model_id TEXT NOT NULL,
 model_version TEXT NOT NULL DEFAULT '1',
 dims INTEGER NOT NULL CHECK(dims > 0 AND dims <= 2048),
 vector_blob BLOB NOT NULL,
 created_at TEXT NOT NULL,
 PRIMARY KEY(entity_type, entity_id, model_id)
);
CREATE INDEX IF NOT EXISTS idx_semantic_brand_type ON semantic_embeddings(brand_id, entity_type, model_id);

CREATE TABLE IF NOT EXISTS feed_article_facts (
 feed_item_id TEXT PRIMARY KEY REFERENCES feed_items(id) ON DELETE CASCADE,
 source_url TEXT NOT NULL,
 domain TEXT NOT NULL,
 title TEXT NOT NULL DEFAULT '',
 author TEXT NOT NULL DEFAULT '',
 published_date TEXT NOT NULL DEFAULT '',
 extracted_text TEXT NOT NULL DEFAULT '',
 headline_only INTEGER NOT NULL DEFAULT 1 CHECK(headline_only IN (0,1)),
 extracted_at TEXT NOT NULL
);
