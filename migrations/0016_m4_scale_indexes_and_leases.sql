-- M4: composite scale indexes for 20+ channels, stage lease recovery indexes, and warmup ramp-up index.

CREATE INDEX IF NOT EXISTS idx_publications_due_queue
    ON publications(status, scheduled_at, account_id)
    WHERE status IN ('SCHEDULED', 'PUBLISHING', 'EXPORTED');

CREATE INDEX IF NOT EXISTS idx_publications_account_posted
    ON publications(account_id, published_at DESC)
    WHERE status IN ('PUBLISHED', 'DRAFT_UPLOADED') AND published_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_platform_accounts_scale_lookup
    ON platform_accounts(brand_id, account_status, platform);

CREATE INDEX IF NOT EXISTS idx_variants_ready_queue
    ON variants(status, storyboard_hold, next_retry_at);

CREATE INDEX IF NOT EXISTS idx_stage_leases_expires
    ON stage_leases(expires_at);
