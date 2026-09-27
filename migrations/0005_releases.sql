CREATE TABLE hub_releases (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    product text NOT NULL DEFAULT '3rdvn-hub' CHECK (product = '3rdvn-hub'),
    version text NOT NULL,
    channel text NOT NULL CHECK (channel IN ('INTERNAL', 'UAT', 'DEMO', 'PARTNER')),
    status text NOT NULL CHECK (status IN ('DRAFT', 'CANDIDATE', 'APPROVED', 'PUBLISHED', 'RETIRED')),
    release_notes text NOT NULL DEFAULT '',
    compatibility text NOT NULL DEFAULT '',
    created_by uuid REFERENCES users (id) ON DELETE SET NULL,
    approved_by uuid REFERENCES users (id) ON DELETE SET NULL,
    published_by uuid REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    approved_at timestamptz,
    published_at timestamptz,
    retired_at timestamptz,
    CHECK (version <> '' AND position('+' IN version) = 0),
    CHECK (
        (status = 'DRAFT' AND approved_at IS NULL AND published_at IS NULL AND retired_at IS NULL)
        OR (status = 'CANDIDATE' AND approved_at IS NULL AND published_at IS NULL AND retired_at IS NULL)
        OR (status = 'APPROVED' AND approved_at IS NOT NULL AND published_at IS NULL AND retired_at IS NULL)
        OR (status = 'PUBLISHED' AND approved_at IS NOT NULL AND published_at IS NOT NULL AND retired_at IS NULL)
        OR (status = 'RETIRED' AND approved_at IS NOT NULL AND published_at IS NOT NULL AND retired_at IS NOT NULL)
    ),
    CHECK (NOT (status IN ('PUBLISHED', 'RETIRED') AND channel = 'PARTNER' AND position('-' IN version) > 0)),
    UNIQUE (product, version, channel)
);

CREATE INDEX hub_releases_status_idx ON hub_releases (status, channel);
