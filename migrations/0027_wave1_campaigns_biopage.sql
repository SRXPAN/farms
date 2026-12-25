-- Wave 1: dedicated client video campaigns + channel attribution support. Additive only.
ALTER TABLE channel_campaigns ADD COLUMN mode TEXT NOT NULL DEFAULT 'caption_cta'
 CHECK(mode IN ('caption_cta','dedicated_video'));
ALTER TABLE channel_campaigns ADD COLUMN brief TEXT NOT NULL DEFAULT ''
 CHECK(length(brief) <= 600);
ALTER TABLE channel_campaigns ADD COLUMN shot_tags TEXT NOT NULL DEFAULT ''
 CHECK(length(shot_tags) <= 240);

ALTER TABLE variants ADD COLUMN campaign_id TEXT REFERENCES channel_campaigns(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_variants_campaign ON variants(campaign_id) WHERE campaign_id IS NOT NULL;

-- Preserve all existing region, format, geo_targets, and CTA rules while binding
-- dedicated_video variants strictly to their owning campaign channel (and allowing
-- them on a client_order channel even when base_mission is growth).
DROP VIEW eligible_variant_accounts;
CREATE VIEW eligible_variant_accounts AS
 SELECT v.id AS variant_id, pa.id AS account_id
 FROM variants v JOIN platform_accounts pa ON pa.brand_id=v.brand_id
 WHERE (pa.region_code IS NULL OR EXISTS (SELECT 1 FROM region_policies rp
           WHERE rp.region_code=pa.region_code AND rp.enabled=1))
   AND (v.recipe_id!='topic_autopilot' OR pa.region_code IS NULL
        OR (pa.lock_format_sec IS NULL AND pa.allocation_mode='auto')
        OR coalesce(pa.lock_format_sec,pa.format_sec)=CASE v.duration_preset WHEN 'rewards_70s' THEN 70 ELSE 40 END)
   AND (v.geo_targets IS NULL OR pa.id IN (SELECT value FROM json_each(v.geo_targets)))
   AND (
     (v.campaign_id IS NOT NULL AND EXISTS (
       SELECT 1 FROM channel_campaigns cc
       WHERE cc.id=v.campaign_id AND cc.channel_id=pa.id
         AND pa.mission!='warmup' AND pa.account_status!='BANNED'
     ))
     OR (v.campaign_id IS NULL AND (v.cta_applied=0 OR (pa.base_mission IN ('own_product','client_order') AND pa.mission!='warmup')))
   );
