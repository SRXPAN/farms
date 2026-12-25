-- A channel in warmup without a start date stayed in phase 1 (1 post / 2 days) forever and never
-- graduated. Every way into WARMING_UP now stamps the start; existing rows are stamped once.
UPDATE platform_accounts SET warmup_started_at=strftime('%Y-%m-%dT%H:%M:%fZ','now')
 WHERE account_status='WARMING_UP' AND coalesce(warmup_started_at,'')='';
CREATE TRIGGER warmup_start_on_update AFTER UPDATE OF account_status ON platform_accounts
WHEN NEW.account_status='WARMING_UP' AND coalesce(NEW.warmup_started_at,'')=''
BEGIN
 UPDATE platform_accounts SET warmup_started_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=NEW.id;
END;
CREATE TRIGGER warmup_start_on_insert AFTER INSERT ON platform_accounts
WHEN NEW.account_status='WARMING_UP' AND coalesce(NEW.warmup_started_at,'')=''
BEGIN
 UPDATE platform_accounts SET warmup_started_at=strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id=NEW.id;
END;
