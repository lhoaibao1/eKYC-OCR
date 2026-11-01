-- Đối soát, đợt 2 — lệnh chi (owner, 2026-10-30: duyệt 2 bước, UNC; bank Techcombank). Members' withdrawal requests
-- (wallet.go) are grouped into a payment order: Kế toán lập → Giám đốc duyệt → chuyển tiền (Techcombank batch file,
-- UNC per person) → đã chi (each withdrawal marked paid as before). Also applied at API start-up (payment_orders.go).
CREATE TABLE IF NOT EXISTS payment_orders (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  code text NOT NULL,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'submitted', 'approved', 'rejected', 'paid', 'cancelled')),
  note text NOT NULL DEFAULT '',
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  submitted_at timestamptz,
  decided_by uuid,
  decided_at timestamptz,
  decision_note text NOT NULL DEFAULT '',
  paid_by uuid,
  paid_at timestamptz,
  paid_on date,
  bank_ref text NOT NULL DEFAULT '',
  UNIQUE (tenant_id, code));
CREATE TABLE IF NOT EXISTS payment_order_lines (
  order_id uuid NOT NULL REFERENCES payment_orders(id) ON DELETE CASCADE,
  withdrawal_id uuid NOT NULL REFERENCES withdrawals(id),
  publisher_id uuid NOT NULL,
  amount bigint NOT NULL,
  tax bigint NOT NULL DEFAULT 0,
  bank_name text NOT NULL DEFAULT '',
  bank_account_number text NOT NULL DEFAULT '',
  bank_account_name text NOT NULL DEFAULT '',
  open boolean NOT NULL DEFAULT true,
  PRIMARY KEY (order_id, withdrawal_id));
-- A withdrawal sits on at most one open order.
CREATE UNIQUE INDEX IF NOT EXISTS payment_order_lines_open_idx ON payment_order_lines (withdrawal_id) WHERE open;
