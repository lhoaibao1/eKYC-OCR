ALTER TABLE domains DROP CONSTRAINT IF EXISTS domains_status_check;
ALTER TABLE domains
    ADD CONSTRAINT domains_status_check CHECK (status IN ('pending', 'verified', 'active', 'disabled'));

ALTER TABLE tenant_branding
    ADD COLUMN secondary_color text NOT NULL DEFAULT '';

CREATE TABLE notifications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id uuid REFERENCES users (id) ON DELETE CASCADE,
    title text NOT NULL,
    body text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz
);

CREATE INDEX notifications_tenant_idx ON notifications (tenant_id, created_at DESC);
