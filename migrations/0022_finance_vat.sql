-- Explicit, configurable VAT on statements and receipts; existing records retain zero VAT.
ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS vat_mode text NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('none','exclusive','inclusive'));
ALTER TABLE finance_statements ADD COLUMN IF NOT EXISTS vat_rate_bps integer NOT NULL DEFAULT 0 CHECK (vat_rate_bps BETWEEN 0 AND 10000);
ALTER TABLE finance_receipts ADD COLUMN IF NOT EXISTS vat_amount bigint NOT NULL DEFAULT 0 CHECK (vat_amount >= 0 AND vat_amount <= amount);
