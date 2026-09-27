CREATE TABLE hub_instances (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    license_id uuid NOT NULL REFERENCES licenses (id) ON DELETE CASCADE,
    api_license_id uuid NOT NULL UNIQUE REFERENCES api_licenses (id) ON DELETE CASCADE,
    domain text NOT NULL,
    current_version text NOT NULL,
    channel text NOT NULL CHECK (channel IN ('INTERNAL', 'UAT', 'DEMO', 'PARTNER')),
    status text NOT NULL CHECK (status IN ('ACTIVE', 'SUSPENDED', 'REVOKED')),
    last_seen_at timestamptz,
    registered_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (domain <> ''),
    CHECK (position('+' IN current_version) = 0 AND current_version <> '')
);

CREATE UNIQUE INDEX hub_instances_active_domain_idx
    ON hub_instances (lower(domain))
    WHERE status = 'ACTIVE';

CREATE INDEX hub_instances_tenant_idx ON hub_instances (tenant_id, registered_at DESC);
