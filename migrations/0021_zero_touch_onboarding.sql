ALTER TABLE android_devices ADD COLUMN onboarding_stage TEXT NOT NULL DEFAULT 'detected'
 CHECK(onboarding_stage IN ('detected','provisioned','awaiting_login','warming_up','ready'));
ALTER TABLE android_devices ADD COLUMN provision_report_json TEXT NOT NULL DEFAULT '[]'
 CHECK(json_valid(provision_report_json) AND json_type(provision_report_json)='array');
ALTER TABLE android_devices ADD COLUMN warmup_days_done INTEGER NOT NULL DEFAULT 0 CHECK(warmup_days_done>=0);
ALTER TABLE android_devices ADD COLUMN warmup_target_days INTEGER NOT NULL DEFAULT 3 CHECK(warmup_target_days BETWEEN 1 AND 30);
ALTER TABLE android_devices ADD COLUMN last_warmup_at TEXT;
ALTER TABLE android_devices ADD COLUMN manual_login_confirmed INTEGER NOT NULL DEFAULT 0 CHECK(manual_login_confirmed IN (0,1));
ALTER TABLE android_devices ADD COLUMN cloned_profile_from TEXT NOT NULL DEFAULT '';
ALTER TABLE android_devices ADD COLUMN onboarding_managed INTEGER NOT NULL DEFAULT 0 CHECK(onboarding_managed IN (0,1));
ALTER TABLE android_devices ADD COLUMN last_check_day TEXT NOT NULL DEFAULT '';
CREATE INDEX android_warming ON android_devices(onboarding_stage,status);
CREATE TRIGGER reset_on_route AFTER UPDATE OF geo_tag,proxy_env_key,wifi_proxy_host,wifi_proxy_port ON android_devices
WHEN OLD.onboarding_managed=1 AND (OLD.geo_tag<>NEW.geo_tag OR OLD.proxy_env_key<>NEW.proxy_env_key
 OR OLD.wifi_proxy_host<>NEW.wifi_proxy_host OR OLD.wifi_proxy_port<>NEW.wifi_proxy_port)
BEGIN
 UPDATE android_devices SET onboarding_stage='detected',manual_login_confirmed=0,warmup_days_done=0,
 last_warmup_at=NULL,last_check_day='',provision_report_json='[]',cloned_profile_from='' WHERE id=NEW.id;
END;

ALTER TABLE brand_feeds ADD COLUMN auto_autopilot INTEGER NOT NULL DEFAULT 0 CHECK(auto_autopilot IN (0,1));
ALTER TABLE brands ADD COLUMN qc_auto_retry INTEGER NOT NULL DEFAULT 0 CHECK(qc_auto_retry IN (0,1));
ALTER TABLE variants ADD COLUMN qc_retry_count INTEGER NOT NULL DEFAULT 0 CHECK(qc_retry_count IN (0,1));
