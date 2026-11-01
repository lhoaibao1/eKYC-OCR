-- What partners have paid us, case by case (owner, 2026-10-30: on doisoat.3rdvn.io.vn "t sẽ làm thanh toán bao nhiêu
-- và còn bao nhiêu"). One row per payment entered; a case's remaining = advertiser_payout - sum(amount). Also applied
-- at API start-up (reconcile_pay.go ensurePartnerPayments).
CREATE TABLE IF NOT EXISTS partner_payments (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
  conversion_id uuid NOT NULL REFERENCES conversions(id) ON DELETE CASCADE,
  amount bigint NOT NULL CHECK (amount > 0),
  paid_on date NOT NULL,
  note text NOT NULL DEFAULT '',
  created_by uuid,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE INDEX IF NOT EXISTS partner_payments_conversion_idx ON partner_payments (tenant_id, conversion_id);
