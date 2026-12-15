-- M2+: open-source $0 trend & news feeds per brand with deduplicated items and draft topic promotion.

CREATE TABLE IF NOT EXISTS brand_feeds (
    id                TEXT PRIMARY KEY,
    brand_id          TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    provider          TEXT NOT NULL CHECK (provider IN ('gamerpower', 'steam_news', 'hackernews', 'reddit_json', 'google_trends_rss')),
    target            TEXT NOT NULL DEFAULT '',
    geo               TEXT NOT NULL DEFAULT 'US',
    poll_interval_min INTEGER NOT NULL DEFAULT 180 CHECK (poll_interval_min BETWEEN 15 AND 10080),
    status            TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'PAUSED')),
    last_polled_at    TEXT,
    last_error        TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL,
    UNIQUE(brand_id, provider, target, geo)
);

CREATE TABLE IF NOT EXISTS feed_items (
    id           TEXT PRIMARY KEY,
    feed_id      TEXT NOT NULL REFERENCES brand_feeds(id) ON DELETE CASCADE,
    brand_id     TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    external_id  TEXT NOT NULL,
    title        TEXT NOT NULL,
    title_fp     TEXT NOT NULL,
    url          TEXT NOT NULL DEFAULT '',
    summary      TEXT NOT NULL DEFAULT '',
    published_at TEXT,
    topic_id     TEXT REFERENCES topics(id) ON DELETE SET NULL,
    status       TEXT NOT NULL DEFAULT 'NEW' CHECK (status IN ('NEW', 'PROMOTED', 'DISMISSED')),
    created_at   TEXT NOT NULL,
    UNIQUE(feed_id, external_id)
);

CREATE INDEX IF NOT EXISTS idx_feed_items_brand_fp ON feed_items(brand_id, title_fp);
CREATE INDEX IF NOT EXISTS idx_feed_items_status ON feed_items(status, created_at DESC);
