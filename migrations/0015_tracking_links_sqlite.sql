-- Tracking links moved to SQLite (owner, 2026-10-03); clicks keep the link id without a foreign key.
-- Also applied at API start-up when missing.
ALTER TABLE clicks DROP CONSTRAINT IF EXISTS clicks_tracking_link_id_fkey;
