-- Match the scheduler and the claim transaction even during per-queue account changes.
CREATE VIEW eligible_variant_accounts AS
 SELECT v.id AS variant_id, pa.id AS account_id
 FROM variants v JOIN platform_accounts pa ON pa.brand_id=v.brand_id
 WHERE (pa.region_code IS NULL OR EXISTS (SELECT 1 FROM region_policies rp
           WHERE rp.region_code=pa.region_code AND rp.enabled=1))
   AND (v.recipe_id!='topic_autopilot' OR pa.region_code IS NULL
        OR (pa.lock_format_sec IS NULL AND pa.allocation_mode='auto')
        OR coalesce(pa.lock_format_sec,pa.format_sec)=CASE v.duration_preset WHEN 'rewards_70s' THEN 70 ELSE 40 END)
   AND (v.geo_targets IS NULL OR pa.id IN (SELECT value FROM json_each(v.geo_targets)));

-- Both ban and creation of a replacement perform bulk UPDATEs. An unsafe row must
-- keep its original owner without cancelling the ban or the other valid moves.
CREATE TRIGGER reject_unsafe_reassignment BEFORE UPDATE OF account_id ON publications
WHEN OLD.status='SCHEDULED' AND NEW.account_id<>OLD.account_id AND (
    OLD.commit_point_reached<>0 OR EXISTS (
        SELECT 1 FROM publications p WHERE p.variant_id=OLD.variant_id
          AND p.account_id=NEW.account_id AND p.status!='SUPERSEDED'
    ) OR NOT EXISTS (
        SELECT 1 FROM eligible_variant_accounts e
        JOIN platform_accounts dest ON dest.id=e.account_id
        JOIN platform_accounts src ON src.id=OLD.account_id
        WHERE e.variant_id=OLD.variant_id AND e.account_id=NEW.account_id
          AND dest.account_status='ACTIVE' AND dest.platform=OLD.platform
          AND dest.brand_id=src.brand_id AND dest.region_code IS src.region_code
    )
)
BEGIN
    UPDATE publications SET status='ACTION_REQUIRED', error_code='NEEDS_HUMAN',
        error_reason=CASE
          WHEN OLD.commit_point_reached<>0 THEN 'Перевірте попередню відправку перед зміною каналу'
          WHEN EXISTS (SELECT 1 FROM publications p WHERE p.variant_id=OLD.variant_id
                       AND p.account_id=NEW.account_id AND p.status!='SUPERSEDED')
            THEN 'На каналі заміни вже є цей ролик'
          ELSE 'Перевірте регіон, формат і канали призначення ролика'
        END,
        worker_boot_id=NULL, locked_at=NULL, next_retry_at=NULL, updated_at=NEW.updated_at
    WHERE id=OLD.id;
    SELECT RAISE(IGNORE);
END;
