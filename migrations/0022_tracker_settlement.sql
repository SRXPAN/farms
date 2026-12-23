-- Pre-0022 imports discarded the partner's status. Preserve every event and
-- replay affected origins once. Unverified conversions cannot drive quotas.
ALTER TABLE tracker_events ADD COLUMN status TEXT NOT NULL DEFAULT 'unverified'
 CHECK (status IN ('unverified','pending','approved','paid','refund'));

UPDATE tracker_events SET status='approved' WHERE kind='click';
UPDATE tracker_events SET status='refund' WHERE kind='refund';
UPDATE tracker_cursor SET seq=0, synced_at=NULL, incomplete=1
 WHERE EXISTS(SELECT 1 FROM tracker_events e WHERE e.origin=tracker_cursor.origin AND e.status='unverified');
CREATE INDEX tracker_unverified ON tracker_events(origin) WHERE status='unverified';

-- One definition of recognized cash for P&L, RPM and the regional allocator.
-- An old refund against a still-unverified conversion cannot create a loss.
CREATE VIEW tracker_ledger AS
 SELECT e.*, CASE
   WHEN kind='conversion' AND status IN ('approved','paid') THEN amount_cents
   WHEN kind='refund' AND status='refund' AND EXISTS (
     SELECT 1 FROM tracker_events c
     WHERE c.origin=e.origin AND c.kind='conversion' AND c.tx_id=e.tx_id
       AND c.click_id=e.click_id AND c.slug=e.slug AND c.amount_cents=e.amount_cents
       AND c.status IN ('approved','paid')) THEN -amount_cents
   ELSE 0 END AS recognized_cents
 FROM tracker_events e;
