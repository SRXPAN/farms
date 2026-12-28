-- One durable held script order per approved row. Cancellation keeps its receipt.
CREATE TABLE producer_orders (
 id TEXT PRIMARY KEY,
 brand_id TEXT NOT NULL,
 revision INTEGER NOT NULL,
 goal_revision INTEGER NOT NULL,
 row_key TEXT NOT NULL,
 topic_id TEXT NOT NULL,
 account_id TEXT NOT NULL,
 slot_at TEXT NOT NULL,
 preset TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('queued','writing','draft','cancelled','failed')),
 variant_id TEXT UNIQUE,
 created_at TEXT NOT NULL,
 CHECK((state='draft')=(variant_id IS NOT NULL)),
 UNIQUE(brand_id,revision,row_key),
 FOREIGN KEY(brand_id,revision) REFERENCES producer_plans(brand_id,revision) ON DELETE CASCADE
);
CREATE INDEX producer_orders_slots ON producer_orders(brand_id,slot_at,account_id) WHERE state IN ('queued','writing','draft');
CREATE UNIQUE INDEX producer_orders_topic ON producer_orders(brand_id,topic_id) WHERE state IN ('queued','writing');
