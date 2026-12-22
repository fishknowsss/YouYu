UPDATE admin_settings
SET traffic_expires_at = '2026-09-11T00:25:00.000Z'
WHERE id = 1 AND (traffic_expires_at IS NULL OR TRIM(traffic_expires_at) = '');

CREATE INDEX IF NOT EXISTS idx_traffic_daily_date_user ON traffic_daily(date, user_id);
