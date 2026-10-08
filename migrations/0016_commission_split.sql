-- Commission split down the sales line (owner, 2026-10-07): one approved order can pay its publisher and, as the
-- difference between levels, their TeamLead and AM. Earnings are one row per (order, person); kind tells the
-- order's own commission from a manager's share. Also applied at API start-up when missing.
ALTER TABLE earnings DROP CONSTRAINT IF EXISTS earnings_conversion_id_key;
CREATE UNIQUE INDEX IF NOT EXISTS earnings_conversion_publisher_key ON earnings (conversion_id, publisher_id);
ALTER TABLE earnings ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'own';
