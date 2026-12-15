-- Phase 6B: physical Android farm via ADB, account-device bindings and telemetry.
CREATE TABLE IF NOT EXISTS android_devices (
    id               TEXT PRIMARY KEY,
    serial           TEXT NOT NULL UNIQUE,
    label            TEXT NOT NULL DEFAULT '',
    model            TEXT NOT NULL DEFAULT '',
    android_version  TEXT NOT NULL DEFAULT '',
    geo_tag          TEXT NOT NULL DEFAULT '',
    profile_override TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'OFFLINE' CHECK (status IN ('ONLINE', 'OFFLINE', 'BUSY', 'ACTION_REQUIRED', 'PAUSED')),
    battery_pct      INTEGER CHECK (battery_pct IS NULL OR (battery_pct >= 0 AND battery_pct <= 100)),
    temperature_c    REAL,
    last_seen_at     TEXT,
    last_error       TEXT NOT NULL DEFAULT '',
    last_screenshot  TEXT NOT NULL DEFAULT '',
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS account_device_bindings (
    account_id  TEXT PRIMARY KEY REFERENCES platform_accounts(id) ON DELETE CASCADE,
    device_id   TEXT NOT NULL REFERENCES android_devices(id) ON DELETE RESTRICT,
    app_package TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_account_device_bindings_device ON account_device_bindings(device_id);
