-- Version 0 means no saved goal. Restoring a goal appends a new version.
CREATE TABLE producer_goals (
    brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK(revision > 0),
    rules TEXT NOT NULL CHECK(json_valid(rules)),
    saved_at TEXT NOT NULL,
    PRIMARY KEY (brand_id, revision)
);
