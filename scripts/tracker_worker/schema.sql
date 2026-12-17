CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT,
  slug TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('click','conversion','refund')),
  click_id TEXT NOT NULL,
  tx_id TEXT NOT NULL,
  amount_cents INTEGER NOT NULL CHECK(amount_cents BETWEEN 0 AND 100000000),
  status TEXT NOT NULL DEFAULT 'approved' CHECK(status IN ('pending','approved','paid','refund')),
  occurred_at TEXT NOT NULL,
  UNIQUE(kind,tx_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS first_click ON events(click_id) WHERE kind='click';
