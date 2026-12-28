CREATE TABLE producer_learning (
 trial_id TEXT NOT NULL REFERENCES producer_trials(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL,
 action TEXT NOT NULL CHECK(action IN ('approved','rejected','revoked')),
 evidence TEXT NOT NULL CHECK(json_valid(evidence)),
 decided_at TEXT NOT NULL,
 review_at TEXT NOT NULL,
 PRIMARY KEY(trial_id,revision)
);
CREATE TRIGGER immutable_learning BEFORE UPDATE ON producer_learning BEGIN
 SELECT RAISE(ABORT,'immutable learning record');
END;
