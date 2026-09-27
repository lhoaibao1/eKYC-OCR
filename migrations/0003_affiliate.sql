CREATE TABLE advertisers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    status text NOT NULL CHECK (status IN ('active', 'disabled')),
    integration_status text NOT NULL CHECK (integration_status IN ('unconfigured', 'configured', 'error')),
    connection text NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX advertisers_tenant_idx ON advertisers (tenant_id, name);

CREATE TABLE projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    advertiser_id uuid NOT NULL REFERENCES advertisers (id),
    name text NOT NULL,
    status text NOT NULL CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX projects_tenant_idx ON projects (tenant_id, advertiser_id);

CREATE TABLE campaigns (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id uuid NOT NULL REFERENCES projects (id),
    name text NOT NULL,
    slug text NOT NULL,
    status text NOT NULL CHECK (status IN ('draft', 'active', 'paused', 'ended', 'archived')),
    destination_url text NOT NULL,
    attribution text NOT NULL DEFAULT 'click' CHECK (attribution IN ('click')),
    postback_token_hash bytea NOT NULL UNIQUE,
    eligibility text NOT NULL DEFAULT 'approval' CHECK (eligibility IN ('open', 'approval')),
    commission text NOT NULL,
    starts_at timestamptz,
    ends_at timestamptz,
    conversion_cap bigint NOT NULL DEFAULT 0 CHECK (conversion_cap >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, slug)
);
CREATE INDEX campaigns_project_idx ON campaigns (tenant_id, project_id);

CREATE TABLE publishers (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    email text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'disabled')),
    group_code text NOT NULL DEFAULT '',
    postback_url text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, email)
);

CREATE TABLE campaign_memberships (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    campaign_id uuid NOT NULL REFERENCES campaigns (id) ON DELETE CASCADE,
    publisher_id uuid NOT NULL REFERENCES publishers (id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('invited', 'pending', 'approved', 'rejected', 'disabled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (campaign_id, publisher_id)
);

CREATE TABLE tracking_links (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id uuid NOT NULL REFERENCES projects (id),
    campaign_id uuid NOT NULL REFERENCES campaigns (id),
    publisher_id uuid NOT NULL REFERENCES publishers (id),
    code text NOT NULL UNIQUE,
    destination_url text NOT NULL,
    sub1 text NOT NULL DEFAULT '',
    sub2 text NOT NULL DEFAULT '',
    sub3 text NOT NULL DEFAULT '',
    sub4 text NOT NULL DEFAULT '',
    sub5 text NOT NULL DEFAULT '',
    utm_source text NOT NULL DEFAULT '',
    utm_medium text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    utm_content text NOT NULL DEFAULT '',
    utm_term text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('active', 'inactive')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tracking_links_tenant_idx ON tracking_links (tenant_id, campaign_id);

CREATE TABLE clicks (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    public_id text NOT NULL UNIQUE,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    tracking_link_id uuid NOT NULL REFERENCES tracking_links (id),
    publisher_id uuid NOT NULL REFERENCES publishers (id),
    campaign_id uuid NOT NULL REFERENCES campaigns (id),
    project_id uuid NOT NULL REFERENCES projects (id),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    ip text NOT NULL DEFAULT '',
    user_agent text NOT NULL DEFAULT '',
    referer text NOT NULL DEFAULT '',
    destination text NOT NULL,
    sub1 text NOT NULL DEFAULT '',
    sub2 text NOT NULL DEFAULT '',
    sub3 text NOT NULL DEFAULT '',
    sub4 text NOT NULL DEFAULT '',
    sub5 text NOT NULL DEFAULT '',
    utm_source text NOT NULL DEFAULT '',
    utm_medium text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    utm_content text NOT NULL DEFAULT '',
    utm_term text NOT NULL DEFAULT ''
);
CREATE INDEX clicks_tenant_idx ON clicks (tenant_id, campaign_id, occurred_at);

CREATE TABLE postback_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    campaign_id uuid NOT NULL REFERENCES campaigns (id),
    raw_body text NOT NULL DEFAULT '',
    normalized text NOT NULL DEFAULT '',
    result text NOT NULL,
    error text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX postback_events_campaign_idx ON postback_events (tenant_id, campaign_id, created_at);

CREATE TABLE conversions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    campaign_id uuid NOT NULL REFERENCES campaigns (id),
    project_id uuid NOT NULL REFERENCES projects (id),
    publisher_id uuid REFERENCES publishers (id),
    click_id uuid REFERENCES clicks (id),
    external_order_id text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'hold', 'cancelled', 'paid')),
    sale_amount bigint NOT NULL CHECK (sale_amount >= 0),
    advertiser_payout bigint NOT NULL,
    publisher_commission bigint NOT NULL,
    network_revenue bigint NOT NULL,
    commission_snapshot text NOT NULL DEFAULT '',
    customer_group text NOT NULL DEFAULT '',
    metadata text NOT NULL DEFAULT '{}',
    approved_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, campaign_id, external_order_id)
);
CREATE INDEX conversions_tenant_idx ON conversions (tenant_id, status, created_at);

CREATE TABLE ledger_entries (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    publisher_id uuid REFERENCES publishers (id),
    conversion_id uuid REFERENCES conversions (id),
    payout_id uuid,
    kind text NOT NULL CHECK (kind IN ('earning', 'clawback', 'adjustment', 'payout')),
    advertiser_amount bigint NOT NULL DEFAULT 0,
    publisher_amount bigint NOT NULL,
    network_amount bigint NOT NULL,
    idempotency_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, idempotency_key)
);
CREATE INDEX ledger_publisher_idx ON ledger_entries (tenant_id, publisher_id, created_at);

CREATE TABLE earnings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    conversion_id uuid NOT NULL UNIQUE REFERENCES conversions (id),
    publisher_id uuid NOT NULL REFERENCES publishers (id),
    amount bigint NOT NULL,
    status text NOT NULL CHECK (status IN ('payable', 'settled', 'reversed')),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX earnings_payable_idx ON earnings (tenant_id, publisher_id, status);

CREATE TABLE payouts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    publisher_id uuid NOT NULL REFERENCES publishers (id),
    status text NOT NULL CHECK (status IN ('draft', 'processing', 'paid', 'failed', 'cancelled')),
    amount bigint NOT NULL CHECK (amount >= 0),
    idempotency_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, idempotency_key)
);

CREATE TABLE payout_lines (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    payout_id uuid NOT NULL REFERENCES payouts (id) ON DELETE CASCADE,
    earning_id uuid NOT NULL UNIQUE REFERENCES earnings (id),
    amount bigint NOT NULL
);

ALTER TABLE ledger_entries
    ADD CONSTRAINT ledger_entries_payout_fk FOREIGN KEY (payout_id) REFERENCES payouts (id);

CREATE TABLE outbox (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    kind text NOT NULL,
    payload text NOT NULL,
    idempotency_key text NOT NULL,
    status text NOT NULL CHECK (status IN ('pending', 'processing', 'delivered', 'failed')),
    attempts integer NOT NULL DEFAULT 0,
    next_attempt_at timestamptz NOT NULL DEFAULT now(),
    last_error text NOT NULL DEFAULT '',
    UNIQUE (tenant_id, idempotency_key)
);

CREATE TABLE integration_profiles (
    project_id uuid PRIMARY KEY REFERENCES projects (id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    adapter text NOT NULL DEFAULT 'generic',
    field_map text NOT NULL DEFAULT '{}',
    status_map text NOT NULL DEFAULT '{}'
);
