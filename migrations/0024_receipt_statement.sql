-- Tiền về recorded from a reconciliation statement belongs to it (owner, 2026-11-01): Đã nhận of a statement is the
-- sum of its receipts, whatever the cases' status. Also applied by ensureFinance (finance.go), with the backfill.
ALTER TABLE finance_receipts ADD COLUMN IF NOT EXISTS statement_id uuid REFERENCES finance_statements(id) ON DELETE SET NULL;
