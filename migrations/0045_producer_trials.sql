CREATE TABLE producer_trials (
 id TEXT PRIMARY KEY,
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 protocol TEXT NOT NULL CHECK(json_valid(protocol)),
 created_at TEXT NOT NULL
);
CREATE INDEX producer_trials_brand ON producer_trials(brand_id,created_at);
CREATE TABLE producer_arms (
 order_id TEXT PRIMARY KEY REFERENCES producer_orders(id) ON DELETE CASCADE,
 trial_id TEXT NOT NULL REFERENCES producer_trials(id) ON DELETE CASCADE,
 pair_no INTEGER NOT NULL CHECK(pair_no>0),
 arm TEXT NOT NULL CHECK(arm IN ('A','B')),
 genre TEXT NOT NULL,
 day TEXT NOT NULL,
 UNIQUE(trial_id,pair_no,arm)
);
CREATE TRIGGER immutable_trial BEFORE UPDATE ON producer_trials BEGIN
 SELECT RAISE(ABORT,'immutable trial protocol');
END;
CREATE TRIGGER immutable_arm BEFORE UPDATE ON producer_arms BEGIN
 SELECT RAISE(ABORT,'immutable trial assignment');
END;
