-- Operational intake copied from old HUB business fields.
-- Reversible: DROP TABLE lost_order_tickets, tktt_records, upl_records;
-- Does not copy old JSON stores or seed rows.

CREATE TABLE upl_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    dossier_code text NOT NULL DEFAULT '',
    campaign_name text NOT NULL DEFAULT '',
    full_name text NOT NULL DEFAULT '',
    cccd text NOT NULL DEFAULT '',
    phone text NOT NULL DEFAULT '',
    amount bigint NOT NULL DEFAULT 0,
    employee_code text NOT NULL DEFAULT '',
    employee_name text NOT NULL DEFAULT '',
    occurred_at timestamptz,
    status text NOT NULL DEFAULT 'Chờ duyệt' CHECK (status IN ('Chờ duyệt', 'Đã duyệt', 'Hủy', 'Hoàn thành')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX upl_records_tenant_idx ON upl_records (tenant_id, created_at DESC);

CREATE TABLE tktt_records (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    dossier_code text NOT NULL DEFAULT '',
    campaign_name text NOT NULL DEFAULT '',
    full_name text NOT NULL DEFAULT '',
    cccd text NOT NULL DEFAULT '',
    phone text NOT NULL DEFAULT '',
    amount bigint NOT NULL DEFAULT 0,
    employee_code text NOT NULL DEFAULT '',
    employee_name text NOT NULL DEFAULT '',
    occurred_at timestamptz,
    status text NOT NULL DEFAULT 'Chờ duyệt' CHECK (status IN ('Chờ duyệt', 'Đã duyệt', 'Hủy', 'Hoàn thành')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tktt_records_tenant_idx ON tktt_records (tenant_id, created_at DESC);

CREATE TABLE lost_order_tickets (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    code text NOT NULL,
    order_code text NOT NULL,
    customer_phone text NOT NULL DEFAULT '',
    campaign_name text NOT NULL DEFAULT '',
    occurred_at text NOT NULL DEFAULT '',
    sale_amount bigint NOT NULL DEFAULT 0,
    description text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'adv_confirmed', 'recorded', 'rejected')),
    status_label text NOT NULL DEFAULT '3RD tiếp nhận',
    rejection_reason_code text NOT NULL DEFAULT '',
    rejection_note text NOT NULL DEFAULT '',
    history jsonb NOT NULL DEFAULT '[]'::jsonb,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, code)
);
CREATE INDEX lost_order_tickets_tenant_idx ON lost_order_tickets (tenant_id, created_at DESC);
