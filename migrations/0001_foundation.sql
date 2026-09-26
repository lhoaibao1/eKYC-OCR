CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL UNIQUE,
    password_hash text NOT NULL,
    display_name text NOT NULL DEFAULT '',
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'inactive', 'locked')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    user_agent text NOT NULL DEFAULT '',
    ip text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE platform_users (
    user_id uuid PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('owner', 'operator', 'support', 'billing')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tenants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    slug text NOT NULL UNIQUE,
    name text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tenant_users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'invited', 'disabled')),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, user_id)
);

CREATE TABLE permissions (
    key text PRIMARY KEY,
    description text NOT NULL DEFAULT ''
);

CREATE TABLE roles (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name text NOT NULL,
    scope text NOT NULL CHECK (scope IN ('SELF', 'TEAM', 'LINE', 'DEPARTMENT', 'TENANT', 'ALL')),
    protected boolean NOT NULL DEFAULT false,
    UNIQUE (tenant_id, name)
);

CREATE TABLE role_permissions (
    role_id uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    permission_key text NOT NULL REFERENCES permissions (key),
    PRIMARY KEY (role_id, permission_key)
);

CREATE TABLE user_roles (
    tenant_user_id uuid NOT NULL REFERENCES tenant_users (id) ON DELETE CASCADE,
    role_id uuid NOT NULL REFERENCES roles (id) ON DELETE CASCADE,
    PRIMARY KEY (tenant_user_id, role_id)
);

CREATE TABLE user_permission_overrides (
    tenant_user_id uuid NOT NULL REFERENCES tenant_users (id) ON DELETE CASCADE,
    permission_key text NOT NULL REFERENCES permissions (key),
    effect text NOT NULL CHECK (effect IN ('allow', 'deny')),
    PRIMARY KEY (tenant_user_id, permission_key)
);

CREATE TABLE modules (
    key text PRIMARY KEY,
    name text NOT NULL,
    description text NOT NULL DEFAULT ''
);

CREATE TABLE module_dependencies (
    module_key text NOT NULL REFERENCES modules (key),
    depends_on text NOT NULL REFERENCES modules (key),
    PRIMARY KEY (module_key, depends_on),
    CHECK (module_key <> depends_on)
);

CREATE TABLE plans (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    code text NOT NULL UNIQUE,
    name text NOT NULL,
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'retired')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plan_modules (
    plan_id uuid NOT NULL REFERENCES plans (id) ON DELETE CASCADE,
    module_key text NOT NULL REFERENCES modules (key),
    PRIMARY KEY (plan_id, module_key)
);

CREATE TABLE plan_quotas (
    plan_id uuid NOT NULL REFERENCES plans (id) ON DELETE CASCADE,
    metric text NOT NULL,
    limit_value bigint NOT NULL CHECK (limit_value >= 0),
    PRIMARY KEY (plan_id, metric)
);

CREATE TABLE licenses (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    plan_id uuid NOT NULL REFERENCES plans (id),
    status text NOT NULL CHECK (status IN ('TRIAL', 'ACTIVE', 'SUSPENDED', 'EXPIRED', 'CANCELLED')),
    starts_at timestamptz NOT NULL,
    expires_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX licenses_tenant_created_idx ON licenses (tenant_id, created_at DESC);

CREATE TABLE license_modules (
    license_id uuid NOT NULL REFERENCES licenses (id) ON DELETE CASCADE,
    module_key text NOT NULL REFERENCES modules (key),
    enabled boolean NOT NULL,
    PRIMARY KEY (license_id, module_key)
);

CREATE TABLE subscriptions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    plan_id uuid NOT NULL REFERENCES plans (id),
    license_id uuid NOT NULL REFERENCES licenses (id) ON DELETE CASCADE,
    status text NOT NULL CHECK (status IN ('TRIAL', 'ACTIVE', 'SUSPENDED', 'EXPIRED', 'CANCELLED')),
    current_period_start timestamptz NOT NULL,
    current_period_end timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_licenses (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id text NOT NULL UNIQUE,
    secret_hash bytea NOT NULL,
    name text NOT NULL DEFAULT '',
    scopes text[] NOT NULL DEFAULT '{}',
    modules text[] NOT NULL DEFAULT '{}',
    rate_limit_per_minute integer NOT NULL DEFAULT 60 CHECK (rate_limit_per_minute >= 0),
    quota_per_day integer NOT NULL DEFAULT 10000 CHECK (quota_per_day >= 0),
    status text NOT NULL CHECK (status IN ('active', 'revoked')),
    expires_at timestamptz,
    ip_allowlist text[] NOT NULL DEFAULT '{}',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE api_license_audit (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    api_license_id uuid NOT NULL REFERENCES api_licenses (id) ON DELETE CASCADE,
    tenant_id uuid NOT NULL,
    action text NOT NULL,
    request_id text NOT NULL DEFAULT '',
    ip text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE usage_counters (
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    metric text NOT NULL,
    window_start timestamptz NOT NULL,
    count bigint NOT NULL DEFAULT 0 CHECK (count >= 0),
    PRIMARY KEY (tenant_id, metric, window_start)
);

CREATE TABLE platform_audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    action text NOT NULL,
    target text NOT NULL DEFAULT '',
    metadata text NOT NULL DEFAULT '{}',
    request_id text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE audit_logs (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    actor_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    action text NOT NULL,
    target text NOT NULL DEFAULT '',
    metadata text NOT NULL DEFAULT '{}',
    request_id text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE domains (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    hostname text NOT NULL UNIQUE,
    kind text NOT NULL CHECK (kind IN ('subdomain', 'custom')),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'active', 'disabled')),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tenant_branding (
    tenant_id uuid PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    brand_name text NOT NULL DEFAULT '',
    logo_url text NOT NULL DEFAULT '',
    favicon_url text NOT NULL DEFAULT '',
    primary_color text NOT NULL DEFAULT '',
    email_from text NOT NULL DEFAULT ''
);
