-- Review 2026-11-02: queries that had no index (postback poll every 20 s, commission follow every 5 min, sync lookups,
-- member-by-email joins). Same statements run in the background on a live database (server.ensureHotIndexes).
CREATE INDEX IF NOT EXISTS conversions_tenant_updated_idx ON conversions (tenant_id, updated_at);
CREATE INDEX IF NOT EXISTS conversions_tenant_publisher_idx ON conversions (tenant_id, publisher_id);
CREATE INDEX IF NOT EXISTS ledger_conversion_idx ON ledger_entries (conversion_id);
CREATE INDEX IF NOT EXISTS clicks_tenant_time_idx ON clicks (tenant_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS clicks_tenant_publisher_idx ON clicks (tenant_id, publisher_id, occurred_at DESC);
CREATE INDEX IF NOT EXISTS users_lower_email_idx ON users (lower(email));
CREATE INDEX IF NOT EXISTS publishers_tenant_lower_email_idx ON publishers (tenant_id, lower(email));
