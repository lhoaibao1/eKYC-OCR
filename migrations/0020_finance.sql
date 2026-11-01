-- Đối soát, đợt 1 — thu từ đối tác (owner, 2026-10-30: "đối soát xịn lên all chức năng thanh toán + nghiệp vụ kế toán
-- UNC … phê duyệt"). Also applied at API start-up (finance.go ensureFinance).
-- Tiền về (báo có): one bank receipt from a partner, spread over its cases as partner_payments rows (receipt_id).
CREATE TABLE IF NOT EXISTS finance_receipts (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  advertiser_id uuid REFERENCES advertisers(id),
  amount bigint NOT NULL CHECK (amount > 0),
  received_on date NOT NULL,
  bank_ref text NOT NULL DEFAULT '',
  note text NOT NULL DEFAULT '',
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS finance_receipts_tenant_idx ON finance_receipts (tenant_id, received_on DESC);
ALTER TABLE partner_payments ADD COLUMN IF NOT EXISTS receipt_id uuid REFERENCES finance_receipts(id) ON DELETE CASCADE;
-- Biên bản đối soát: a partner's cases of one approval month, frozen when made; draft → sent → confirmed → locked.
CREATE TABLE IF NOT EXISTS finance_statements (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  advertiser_id uuid NOT NULL REFERENCES advertisers(id),
  period text NOT NULL,
  status text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'sent', 'confirmed', 'locked')),
  our_amount bigint NOT NULL DEFAULT 0,
  partner_amount bigint,
  diff_note text NOT NULL DEFAULT '',
  invoice_no text NOT NULL DEFAULT '',
  invoice_date date,
  invoice_amount bigint,
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, advertiser_id, period));
CREATE TABLE IF NOT EXISTS finance_statement_items (
  statement_id uuid NOT NULL REFERENCES finance_statements(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  owed bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (statement_id, conversion_id));
-- Chứng từ: files attached to a receipt, a statement or (đợt 2) a payout batch; stored sealed (area "finance").
CREATE TABLE IF NOT EXISTS finance_files (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  owner_kind text NOT NULL,
  owner_id uuid NOT NULL,
  stored text NOT NULL,
  name text NOT NULL,
  mime text NOT NULL,
  size int NOT NULL,
  uploaded_by uuid,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS finance_files_owner_idx ON finance_files (tenant_id, owner_kind, owner_id);
