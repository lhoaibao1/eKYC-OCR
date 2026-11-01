-- Hóa đơn of a reconciliation statement (owner, 2026-11-01): "vat" Có xuất VAT (invoice number kept to find it later)
-- or "tncn" Không VAT, trừ TNCN (signed personally). A label only; VAT sums are the same. Also in ensureFinance.
ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS invoice_kind text NOT NULL DEFAULT 'vat' CHECK (invoice_kind IN ('vat','tncn'));
