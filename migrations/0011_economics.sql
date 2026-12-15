-- Local mirror, keyed by feed and upstream sequence. No credentials, partner order IDs or visitor data.
ALTER TABLE publications ADD COLUMN tracking_url TEXT NOT NULL DEFAULT '';
ALTER TABLE publications ADD COLUMN tracker_origin TEXT NOT NULL DEFAULT '';
CREATE TABLE tracker_cursor (
 origin TEXT PRIMARY KEY, seq INTEGER NOT NULL, synced_at TEXT,
 incomplete INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE tracker_events (
 origin TEXT NOT NULL, seq INTEGER NOT NULL,
 slug TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('click','conversion','refund')),
 click_id TEXT NOT NULL, tx_id TEXT NOT NULL,
 amount_cents INTEGER NOT NULL CHECK(amount_cents BETWEEN 0 AND 100000000),
 occurred_at TEXT NOT NULL,
 PRIMARY KEY(origin,seq), UNIQUE(origin,kind,tx_id)
);
CREATE INDEX tracker_lookup ON tracker_events(origin,slug,kind,occurred_at);
CREATE INDEX tracker_time ON tracker_events(occurred_at,kind);
CREATE VIEW public_clicks AS
 SELECT p.id,p.redirect_slug IS NOT NULL AS tracked,
 CASE WHEN p.redirect_slug IS NULL THEN
  (SELECT clicks FROM publication_metrics WHERE publication_id=p.id AND (origin='manual' OR (origin='legacy' AND clicks>0))
   ORDER BY collected_at DESC,id DESC LIMIT 1)
 ELSE (SELECT count(*) FROM tracker_events WHERE kind='click' AND origin=p.tracker_origin
  AND slug=p.redirect_slug AND occurred_at>=p.published_at) END AS clicks,
 CASE WHEN p.redirect_slug IS NOT NULL AND tc.incomplete=0 THEN tc.synced_at END AS synced
 FROM publications p LEFT JOIN tracker_cursor tc ON tc.origin=p.tracker_origin
 WHERE p.status='PUBLISHED' AND p.studio_visibility='public';

-- One row per network attempt. Charge in millionths of a USD, preserve unknowns.
CREATE TABLE llm_usage (
 id INTEGER PRIMARY KEY,
 at TEXT NOT NULL, model TEXT NOT NULL, local INTEGER NOT NULL,
 input_tokens INTEGER, output_tokens INTEGER, cost_micro INTEGER,
 success INTEGER NOT NULL
);
CREATE INDEX usage_by_date ON llm_usage(at);
CREATE TABLE usage_share (
 usage_id INTEGER NOT NULL REFERENCES llm_usage(id),
 account_id TEXT NOT NULL, amount_micro INTEGER,
 PRIMARY KEY(usage_id,account_id)
);
-- Rates roll forward until changed. An explicit 0+0 is different from missing.
CREATE TABLE account_rates (
 account_id TEXT NOT NULL REFERENCES platform_accounts(id),
 month TEXT NOT NULL, proxy_cents INTEGER NOT NULL, fixed_cents INTEGER NOT NULL,
 PRIMARY KEY(account_id,month)
);
CREATE TABLE platform_revenue (
 account_id TEXT NOT NULL REFERENCES platform_accounts(id),
 reference TEXT NOT NULL, month TEXT NOT NULL, cents INTEGER NOT NULL,
 PRIMARY KEY(account_id,reference)
);
CREATE INDEX revenue_month ON platform_revenue(month,account_id);
