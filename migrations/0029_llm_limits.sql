-- Fail closed across process restarts. Store opaque job keys and counts, never request bodies.
CREATE TABLE llm_reservations (
 id INTEGER PRIMARY KEY,
 day TEXT NOT NULL,
 job TEXT NOT NULL,
 tokens INTEGER NOT NULL CHECK(tokens>=0),
 usage_id INTEGER UNIQUE REFERENCES llm_usage(id)
);
CREATE INDEX llm_reservation_day ON llm_reservations(day,tokens);
CREATE INDEX llm_reservation_job ON llm_reservations(job,day,tokens);
-- Include calls already made today before the upgrade. A missing historical usage stays unknown.
INSERT INTO llm_reservations(day,job,tokens,usage_id)
 SELECT substr(at,1,10),'historical',coalesce(input_tokens+output_tokens,0),id
 FROM llm_usage WHERE local=0 AND at>=date('now');
CREATE TABLE llm_circuits (
 endpoint TEXT PRIMARY KEY,
 failures INTEGER NOT NULL DEFAULT 0,
 blocked_until TEXT NOT NULL DEFAULT ''
);
