-- Orders of drawings from a cloud model. A call is counted and its price reserved before it is sent, and never given back
-- after that, so a restart or a lost answer cannot refill the limit of an order.
CREATE TABLE cloud_orders (
 id TEXT PRIMARY KEY,
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 character TEXT NOT NULL,
 name TEXT NOT NULL,
 look TEXT NOT NULL,
 state TEXT NOT NULL DEFAULT 'DRAFT' CHECK(state IN ('DRAFT','TRIAL','PICK','BATCH','CHECK','REVIEW','DONE','STOP','STOPPED')),
 refs TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(refs)),
 outfits TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(outfits)),
 uploads TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(uploads)),
 consents TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(consents)),
 max_calls INTEGER NOT NULL DEFAULT 0 CHECK(max_calls>=0),
 max_micro INTEGER NOT NULL DEFAULT 0 CHECK(max_micro>=0),
 until_at TEXT,
 price_draw INTEGER NOT NULL DEFAULT 0,
 price_edit INTEGER NOT NULL DEFAULT 0,
 base_sha TEXT,
 neck INTEGER NOT NULL DEFAULT 0,
 neck_x INTEGER NOT NULL DEFAULT 0,
 neck_y INTEGER NOT NULL DEFAULT 0,
 edition TEXT,
 note TEXT NOT NULL DEFAULT '',
 closed_at TEXT,
 created_at TEXT NOT NULL,
 updated_at TEXT NOT NULL
);
CREATE INDEX cloud_orders_brand ON cloud_orders(brand_id,created_at);
CREATE TABLE cloud_calls (
 id TEXT PRIMARY KEY,
 order_id TEXT NOT NULL REFERENCES cloud_orders(id) ON DELETE CASCADE,
 part TEXT NOT NULL,
 attempt INTEGER NOT NULL CHECK(attempt>0),
 state TEXT NOT NULL DEFAULT 'PLANNED' CHECK(state IN ('PLANNED','SENDING','SENT','UNKNOWN','DONE','FAILED','LOST','CANCELED')),
 spent INTEGER NOT NULL DEFAULT 0 CHECK(spent IN (0,1)),
 reserve_micro INTEGER NOT NULL DEFAULT 0 CHECK(reserve_micro>=0),
 prompt TEXT NOT NULL,
 seed INTEGER NOT NULL,
 provider_id TEXT,
 status_url TEXT NOT NULL DEFAULT '',
 result_url TEXT NOT NULL DEFAULT '',
 cancel_url TEXT NOT NULL DEFAULT '',
 cancel_asked INTEGER NOT NULL DEFAULT 0,
 sha256 TEXT NOT NULL DEFAULT '',
 fit TEXT NOT NULL DEFAULT '' CHECK(fit IN ('','ok','bad','drop')),
 poses TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(poses)),
 reason TEXT NOT NULL DEFAULT '',
 sent_at TEXT,
 ended_at TEXT,
 UNIQUE(order_id,part,attempt)
);
CREATE UNIQUE INDEX cloud_calls_provider ON cloud_calls(provider_id) WHERE provider_id IS NOT NULL;
