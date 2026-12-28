CREATE TABLE producer_pilot (
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL,
 mode TEXT NOT NULL CHECK(mode IN ('observe','manual','off')),
 started_at TEXT NOT NULL,
 baseline TEXT NOT NULL CHECK(json_valid(baseline)),
 PRIMARY KEY(brand_id,revision)
);
CREATE TABLE producer_time (
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 week TEXT NOT NULL,
 minutes INTEGER NOT NULL CHECK(minutes BETWEEN 0 AND 10080),
 recorded_at TEXT NOT NULL,
 PRIMARY KEY(brand_id,week)
);
CREATE TABLE producer_events (
 order_id TEXT NOT NULL REFERENCES producer_orders(id) ON DELETE CASCADE,
 state TEXT NOT NULL, at TEXT NOT NULL,
 PRIMARY KEY(order_id,state)
);
CREATE TRIGGER producer_order_event AFTER UPDATE OF state ON producer_orders WHEN OLD.state!=NEW.state BEGIN
 INSERT OR IGNORE INTO producer_events VALUES(NEW.id,NEW.state,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
END;
