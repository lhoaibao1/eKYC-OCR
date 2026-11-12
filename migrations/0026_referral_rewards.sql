-- Mời CTV (owner, 2026-11-07: "nó như 1 cái chiến dịch bth … vẫn lên đơn như bth"): whoever a member invited, once
-- they have finished eKYC and have a disbursed order in a tier of the MOI-CTV campaign's table, gets the inviter one
-- order on that campaign, paid like any commission. Same statements run at startup (server.ensureReferralRewards),
-- since Prod is not migrated by a separate step. No foreign keys: the rows outlive a deleted member.

-- Who invited whom (kept apart from member_manager, which says who manages whom).
CREATE TABLE IF NOT EXISTS member_referrals (
  invitee_member_id uuid PRIMARY KEY,
  tenant_id uuid NOT NULL,
  referrer_member_id uuid NOT NULL,
  source text NOT NULL DEFAULT 'signup',
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (invitee_member_id <> referrer_member_id)
);
CREATE INDEX IF NOT EXISTS member_referrals_referrer_idx ON member_referrals (tenant_id, referrer_member_id, created_at DESC);

-- One MOI-CTV order per invited person, ever, and one per source order: the ledger that keeps the scan from putting
-- two orders on anyone. The money itself is the order (conversions) and what it earns; reward_amount and tier are the
-- table row when the order was made, for history only.
CREATE TABLE IF NOT EXISTS referral_rewards (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL,
  invitee_member_id uuid NOT NULL,
  referrer_member_id uuid NOT NULL,
  invitee_publisher_id uuid,
  referrer_publisher_id uuid,
  source_conversion_id uuid NOT NULL,
  conversion_id uuid,
  order_code text NOT NULL DEFAULT '',
  source_order_code text NOT NULL DEFAULT '',
  source_amount bigint NOT NULL DEFAULT 0,
  reward_amount bigint NOT NULL DEFAULT 0,
  tier jsonb NOT NULL DEFAULT '{}',
  flags text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, invitee_member_id),
  UNIQUE (source_conversion_id),
  UNIQUE (conversion_id)
);
CREATE INDEX IF NOT EXISTS referral_rewards_referrer_idx ON referral_rewards (tenant_id, referrer_member_id);
