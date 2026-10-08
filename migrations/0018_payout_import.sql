-- Commission balances from the owner's Excel file and members' withdrawals (owner, 2026-10-08: "khi có file up lên là
-- có số tiền khả dụng cho từng user rồi nó tự bấm rút tiền"). Also applied at API start-up (ensureWallet,
-- ensureSplitEarnings).
CREATE TABLE IF NOT EXISTS wallet_credits (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  publisher_id uuid NOT NULL REFERENCES publishers(id),
  period text NOT NULL,
  gross bigint NOT NULL DEFAULT 0,
  tax bigint NOT NULL DEFAULT 0,
  amount bigint NOT NULL CHECK (amount > 0),
  note text NOT NULL DEFAULT '',
  idempotency_key text NOT NULL,
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, idempotency_key));
CREATE INDEX IF NOT EXISTS wallet_credits_publisher_idx ON wallet_credits (tenant_id, publisher_id);
CREATE TABLE IF NOT EXISTS withdrawals (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  publisher_id uuid NOT NULL REFERENCES publishers(id),
  amount bigint NOT NULL CHECK (amount > 0),
  status text NOT NULL CHECK (status IN ('pending', 'paid', 'rejected', 'cancelled')),
  bank_name text NOT NULL DEFAULT '',
  bank_account_number text NOT NULL DEFAULT '',
  bank_account_name text NOT NULL DEFAULT '',
  note text NOT NULL DEFAULT '',
  requested_at timestamptz NOT NULL DEFAULT now(),
  decided_at timestamptz,
  decided_by uuid);
CREATE INDEX IF NOT EXISTS withdrawals_publisher_idx ON withdrawals (tenant_id, publisher_id);
-- Columns added to payouts on the first try (payout slips recorded from a file); kept, unused by the wallet.
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS period text NOT NULL DEFAULT '';
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS ref text NOT NULL DEFAULT '';
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS gross bigint NOT NULL DEFAULT 0;
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS tax bigint NOT NULL DEFAULT 0;
ALTER TABLE payouts ADD COLUMN IF NOT EXISTS source text NOT NULL DEFAULT '';
