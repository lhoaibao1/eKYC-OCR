-- name: CreateUser :one
INSERT INTO users (email, password_hash, display_name, status)
VALUES ($1, $2, $3, $4)
RETURNING id, email, password_hash, display_name, status, created_at, updated_at;

-- name: GetUserByEmail :one
SELECT id, email, password_hash, display_name, status, created_at, updated_at
FROM users
WHERE email = $1;

-- name: GetUserByID :one
SELECT id, email, password_hash, display_name, status, created_at, updated_at
FROM users
WHERE id = $1;

-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, expires_at, user_agent, ip)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, user_id, token_hash, expires_at, revoked_at, user_agent, ip, created_at;

-- name: GetActiveSession :one
SELECT id, user_id, token_hash, expires_at, revoked_at, user_agent, ip, created_at
FROM sessions
WHERE token_hash = $1
  AND revoked_at IS NULL
  AND expires_at > now();

-- name: RevokeSession :exec
UPDATE sessions
SET revoked_at = now()
WHERE token_hash = $1
  AND revoked_at IS NULL;

-- name: CreatePlatformUser :exec
INSERT INTO platform_users (user_id, role)
VALUES ($1, $2);

-- name: GetPlatformUser :one
SELECT user_id, role, created_at
FROM platform_users
WHERE user_id = $1;

-- name: CountPlatformUsers :one
SELECT count(*)::bigint AS count
FROM platform_users;

-- name: CreateTenant :one
INSERT INTO tenants (slug, name, status)
VALUES ($1, $2, 'active')
RETURNING id, slug, name, status, created_at, updated_at;

-- name: ListTenants :many
SELECT id, slug, name, status, created_at, updated_at
FROM tenants
ORDER BY created_at DESC;

-- name: GetTenant :one
SELECT id, slug, name, status, created_at, updated_at
FROM tenants
WHERE id = $1;

-- name: CreateTenantUser :one
INSERT INTO tenant_users (tenant_id, user_id, status)
VALUES ($1, $2, $3)
RETURNING id, tenant_id, user_id, status, created_at;

-- name: GetMembership :one
SELECT id, tenant_id, user_id, status, created_at
FROM tenant_users
WHERE tenant_id = $1
  AND user_id = $2;

-- name: ListMembershipsByUser :many
SELECT tu.id, tu.tenant_id, tu.user_id, tu.status, tu.created_at, t.slug, t.name, t.status AS tenant_status
FROM tenant_users tu
JOIN tenants t ON t.id = tu.tenant_id
WHERE tu.user_id = $1
ORDER BY t.slug;

-- name: ListMembers :many
SELECT tu.id, tu.tenant_id, tu.user_id, tu.status, tu.created_at, u.email, u.display_name
FROM tenant_users tu
JOIN users u ON u.id = tu.user_id
WHERE tu.tenant_id = $1
ORDER BY u.email;

-- name: GetMember :one
SELECT tu.id, tu.tenant_id, tu.user_id, tu.status, tu.created_at, u.email, u.display_name
FROM tenant_users tu
JOIN users u ON u.id = tu.user_id
WHERE tu.id = $1
  AND tu.tenant_id = $2;

-- name: ListPermissionKeys :many
SELECT key
FROM permissions
ORDER BY key;

-- name: CreateRole :one
INSERT INTO roles (tenant_id, name, scope, protected)
VALUES ($1, $2, $3, $4)
RETURNING id, tenant_id, name, scope, protected;

-- name: ListRoles :many
SELECT id, tenant_id, name, scope, protected
FROM roles
WHERE tenant_id = $1
ORDER BY name;

-- name: GetRole :one
SELECT id, tenant_id, name, scope, protected
FROM roles
WHERE id = $1
  AND tenant_id = $2;

-- name: AddRolePermission :exec
INSERT INTO role_permissions (role_id, permission_key)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: AssignUserRole :exec
INSERT INTO user_roles (tenant_user_id, role_id)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: ClearUserRoles :exec
DELETE FROM user_roles
WHERE tenant_user_id = $1;

-- name: ListUserGrants :many
SELECT r.scope, rp.permission_key
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
JOIN role_permissions rp ON rp.role_id = r.id
WHERE ur.tenant_user_id = $1;

-- name: ListUserScopes :many
SELECT r.scope
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.tenant_user_id = $1;

-- name: ListOverrides :many
SELECT permission_key, effect
FROM user_permission_overrides
WHERE tenant_user_id = $1;

-- name: UpsertOverride :exec
INSERT INTO user_permission_overrides (tenant_user_id, permission_key, effect)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_user_id, permission_key) DO UPDATE
SET effect = EXCLUDED.effect;

-- name: CountProtectedAssignments :one
SELECT count(*)::bigint AS count
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE r.tenant_id = $1
  AND r.protected = true;

-- name: MemberHasProtectedRole :one
SELECT count(*)::bigint AS count
FROM user_roles ur
JOIN roles r ON r.id = ur.role_id
WHERE ur.tenant_user_id = $1
  AND r.protected = true;

-- name: ListModules :many
SELECT key, name, description
FROM modules
ORDER BY key;

-- name: ListModuleDeps :many
SELECT module_key, depends_on
FROM module_dependencies
ORDER BY module_key, depends_on;

-- name: CreatePlan :one
INSERT INTO plans (code, name)
VALUES ($1, $2)
RETURNING id, code, name, status, created_at;

-- name: ListPlans :many
SELECT id, code, name, status, created_at
FROM plans
ORDER BY code;

-- name: GetPlanByCode :one
SELECT id, code, name, status, created_at
FROM plans
WHERE code = $1;

-- name: AddPlanModule :exec
INSERT INTO plan_modules (plan_id, module_key)
VALUES ($1, $2)
ON CONFLICT DO NOTHING;

-- name: AddPlanQuota :exec
INSERT INTO plan_quotas (plan_id, metric, limit_value)
VALUES ($1, $2, $3)
ON CONFLICT (plan_id, metric) DO UPDATE
SET limit_value = EXCLUDED.limit_value;

-- name: ListPlanModules :many
SELECT module_key
FROM plan_modules
WHERE plan_id = $1
ORDER BY module_key;

-- name: ListPlanQuotas :many
SELECT metric, limit_value
FROM plan_quotas
WHERE plan_id = $1
ORDER BY metric;

-- name: CancelOpenLicenses :exec
UPDATE licenses
SET status = 'CANCELLED'
WHERE tenant_id = $1
  AND status IN ('TRIAL', 'ACTIVE');

-- name: CreateLicense :one
INSERT INTO licenses (tenant_id, plan_id, status, starts_at, expires_at)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, tenant_id, plan_id, status, starts_at, expires_at, created_at;

-- name: CreateSubscription :exec
INSERT INTO subscriptions (tenant_id, plan_id, license_id, status, current_period_start, current_period_end)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetCurrentLicense :one
SELECT l.id, l.tenant_id, l.plan_id, l.status, l.starts_at, l.expires_at, l.created_at,
       p.code AS plan_code, p.name AS plan_name
FROM licenses l
JOIN plans p ON p.id = l.plan_id
WHERE l.tenant_id = $1
ORDER BY l.created_at DESC
LIMIT 1;

-- name: ListLicenseOverrides :many
SELECT module_key, enabled
FROM license_modules
WHERE license_id = $1
ORDER BY module_key;

-- name: UpsertLicenseModule :exec
INSERT INTO license_modules (license_id, module_key, enabled)
VALUES ($1, $2, $3)
ON CONFLICT (license_id, module_key) DO UPDATE
SET enabled = EXCLUDED.enabled;

-- name: GetPlanQuotaForLicense :one
SELECT pq.limit_value
FROM plan_quotas pq
JOIN licenses l ON l.plan_id = pq.plan_id
WHERE l.id = $1
  AND pq.metric = $2;

-- name: CreateAPILicense :one
INSERT INTO api_licenses (
    tenant_id, client_id, secret_hash, name, scopes, modules,
    rate_limit_per_minute, quota_per_day, status, expires_at, ip_allowlist
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, 'active', $9, $10
)
RETURNING id, tenant_id, client_id, name, scopes, modules, rate_limit_per_minute, quota_per_day, status, expires_at, ip_allowlist, created_at;

-- name: GetAPILicenseByClientID :one
SELECT id, tenant_id, client_id, secret_hash, name, scopes, modules,
       rate_limit_per_minute, quota_per_day, status, expires_at, ip_allowlist, created_at
FROM api_licenses
WHERE client_id = $1;

-- name: ListAPILicenses :many
SELECT id, tenant_id, client_id, name, scopes, modules,
       rate_limit_per_minute, quota_per_day, status, expires_at, ip_allowlist, created_at
FROM api_licenses
WHERE tenant_id = $1
ORDER BY created_at DESC;

-- name: RevokeAPILicense :execrows
UPDATE api_licenses
SET status = 'revoked'
WHERE id = $1
  AND tenant_id = $2
  AND status = 'active';

-- name: InsertAPILicenseAudit :exec
INSERT INTO api_license_audit (api_license_id, tenant_id, action, request_id, ip)
VALUES ($1, $2, $3, $4, $5);

-- name: AddUsageCapped :one
INSERT INTO usage_counters AS u (tenant_id, metric, window_start, count)
VALUES (sqlc.arg(tenant_id), sqlc.arg(metric), sqlc.arg(window_start), sqlc.arg(amount))
ON CONFLICT (tenant_id, metric, window_start) DO UPDATE
SET count = u.count + EXCLUDED.count
WHERE u.count + EXCLUDED.count <= sqlc.arg(limit_value)
RETURNING count;

-- name: AddUsage :one
INSERT INTO usage_counters AS u (tenant_id, metric, window_start, count)
VALUES (sqlc.arg(tenant_id), sqlc.arg(metric), sqlc.arg(window_start), sqlc.arg(amount))
ON CONFLICT (tenant_id, metric, window_start) DO UPDATE
SET count = u.count + EXCLUDED.count
RETURNING count;

-- name: ListUsage :many
SELECT metric, window_start, count
FROM usage_counters
WHERE tenant_id = $1
  AND window_start >= $2
  AND window_start < $3
ORDER BY window_start, metric;

-- name: InsertPlatformAudit :exec
INSERT INTO platform_audit_logs (actor_user_id, action, target, metadata, request_id)
VALUES ($1, $2, $3, $4, $5);

-- name: ListPlatformAudit :many
SELECT id, actor_user_id, action, target, metadata, request_id, created_at
FROM platform_audit_logs
ORDER BY id DESC
LIMIT sqlc.arg(row_limit);

-- name: InsertTenantAudit :exec
INSERT INTO audit_logs (tenant_id, actor_user_id, action, target, metadata, request_id)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: UpsertBranding :exec
INSERT INTO tenant_branding (tenant_id, brand_name)
VALUES ($1, $2)
ON CONFLICT (tenant_id) DO UPDATE
SET brand_name = EXCLUDED.brand_name;
