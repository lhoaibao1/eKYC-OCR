-- Hóa đơn "Không VAT, trừ TNCN" on a reconciliation statement (owner, 2026-11-01): a fourth vat_mode whose rate in
-- vat_rate_bps is the personal income tax withheld. Also applied at startup by ensureFinance (finance.go).
ALTER TABLE finance_statements DROP CONSTRAINT IF EXISTS finance_statements_vat_mode_check;
ALTER TABLE finance_statements ADD CONSTRAINT finance_statements_vat_mode_check CHECK (vat_mode IN ('none','exclusive','inclusive','tncn'));
