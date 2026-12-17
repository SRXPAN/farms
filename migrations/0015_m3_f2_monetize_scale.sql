-- M3+F2: QC-gated CTA slots, hit replication rules, brand offers for BioPage, and Android sing-box proxy fields.

ALTER TABLE variants ADD COLUMN cta_rotate INTEGER NOT NULL DEFAULT 0 CHECK (cta_rotate IN (0, 1));
ALTER TABLE variants ADD COLUMN cta_slot_counted INTEGER NOT NULL DEFAULT 0 CHECK (cta_slot_counted IN (0, 1));
UPDATE variants SET cta_slot_counted = 1 WHERE qc_status = 'PASSED';

CREATE TABLE IF NOT EXISTS replication_rules (
    id               TEXT PRIMARY KEY,
    source_brand_id  TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    target_brand_id  TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    min_views_24h    INTEGER NOT NULL DEFAULT 5000 CHECK (min_views_24h >= 0),
    min_views_48h    INTEGER NOT NULL DEFAULT 10000 CHECK (min_views_48h >= 0),
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL,
    CHECK (source_brand_id != target_brand_id),
    UNIQUE (source_brand_id, target_brand_id)
);

CREATE TABLE IF NOT EXISTS variant_replications (
    id                    TEXT PRIMARY KEY,
    source_publication_id TEXT NOT NULL REFERENCES publications(id) ON DELETE CASCADE,
    source_variant_id     TEXT NOT NULL REFERENCES variants(id) ON DELETE CASCADE,
    target_brand_id       TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    target_variant_id     TEXT REFERENCES variants(id) ON DELETE SET NULL,
    target_language       TEXT NOT NULL,
    status                TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'CREATED', 'FAILED')),
    error_reason          TEXT NOT NULL DEFAULT '',
    created_at            TEXT NOT NULL,
    updated_at            TEXT NOT NULL,
    UNIQUE (source_publication_id, target_brand_id)
);
CREATE INDEX IF NOT EXISTS idx_variant_replications_target ON variant_replications(target_brand_id, status);

CREATE TABLE IF NOT EXISTS brand_offers (
    id          TEXT PRIMARY KEY,
    brand_id    TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    url         TEXT NOT NULL,
    badge       TEXT NOT NULL DEFAULT '',
    sort_order  INTEGER NOT NULL DEFAULT 0,
    active      INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0, 1)),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_brand_offers_brand ON brand_offers(brand_id, active, sort_order);

ALTER TABLE android_devices ADD COLUMN proxy_env_key TEXT NOT NULL DEFAULT '';
ALTER TABLE android_devices ADD COLUMN wifi_proxy_host TEXT NOT NULL DEFAULT '';
ALTER TABLE android_devices ADD COLUMN wifi_proxy_port INTEGER NOT NULL DEFAULT 0 CHECK (wifi_proxy_port BETWEEN 0 AND 65535);
