-- Commissions paid in parts with due dates, and payment slips the HUB prepares (owner, 2026-10-07). Also applied at
-- API start-up when missing (ensureSplitEarnings).
ALTER TABLE earnings ADD COLUMN IF NOT EXISTS part smallint NOT NULL DEFAULT 1;
ALTER TABLE earnings ADD COLUMN IF NOT EXISTS due_on date;
CREATE UNIQUE INDEX IF NOT EXISTS earnings_conversion_publisher_part_key ON earnings (conversion_id, publisher_id, part);
DROP INDEX IF EXISTS earnings_conversion_publisher_key;
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS paid_at timestamptz;
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS note text NOT NULL DEFAULT '';
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS auto boolean NOT NULL DEFAULT false;
ALTER TABLE earnings ADD COLUMN IF NOT EXISTS on_hold boolean NOT NULL DEFAULT false;
