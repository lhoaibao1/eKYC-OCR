-- name: CreateHubInstance :one
INSERT INTO hub_instances (
    tenant_id, license_id, api_license_id, domain, current_version, channel, status
) VALUES (
    sqlc.arg(tenant_id), sqlc.arg(license_id), sqlc.arg(api_license_id),
    sqlc.arg(domain), sqlc.arg(current_version), sqlc.arg(channel), 'ACTIVE'
)
RETURNING id;

-- name: GetHubInstance :one
SELECT i.id, i.tenant_id, t.name AS tenant_name, i.license_id, l.status AS license_status,
    i.api_license_id, a.client_id, i.domain, i.current_version, i.channel, i.status,
    i.last_seen_at, i.registered_at, i.updated_at
FROM hub_instances i
JOIN tenants t ON t.id = i.tenant_id
JOIN licenses l ON l.id = i.license_id
JOIN api_licenses a ON a.id = i.api_license_id
WHERE i.id = $1;

-- name: ListHubInstances :many
SELECT i.id, i.tenant_id, t.name AS tenant_name, i.license_id, l.status AS license_status,
    i.api_license_id, a.client_id, i.domain, i.current_version, i.channel, i.status,
    i.last_seen_at, i.registered_at, i.updated_at
FROM hub_instances i
JOIN tenants t ON t.id = i.tenant_id
JOIN licenses l ON l.id = i.license_id
JOIN api_licenses a ON a.id = i.api_license_id
ORDER BY i.registered_at DESC;

-- name: ListHubInstancesByTenant :many
SELECT i.id, i.tenant_id, t.name AS tenant_name, i.license_id, l.status AS license_status,
    i.api_license_id, a.client_id, i.domain, i.current_version, i.channel, i.status,
    i.last_seen_at, i.registered_at, i.updated_at
FROM hub_instances i
JOIN tenants t ON t.id = i.tenant_id
JOIN licenses l ON l.id = i.license_id
JOIN api_licenses a ON a.id = i.api_license_id
WHERE i.tenant_id = $1
ORDER BY i.registered_at DESC;


-- name: GetHubInstanceByAPILicense :one
SELECT i.id, i.tenant_id, t.name AS tenant_name, i.license_id, l.status AS license_status,
    i.api_license_id, a.client_id, i.domain, i.current_version, i.channel, i.status,
    i.last_seen_at, i.registered_at, i.updated_at
FROM hub_instances i
JOIN tenants t ON t.id = i.tenant_id
JOIN licenses l ON l.id = i.license_id
JOIN api_licenses a ON a.id = i.api_license_id
WHERE i.api_license_id = $1;

-- name: TouchHubInstance :one
UPDATE hub_instances
SET last_seen_at = now(), updated_at = now()
WHERE id = $1
  AND status = 'ACTIVE'
RETURNING id;

-- name: SetHubInstanceVersion :one
UPDATE hub_instances
SET current_version = sqlc.arg(current_version), updated_at = now()
WHERE id = sqlc.arg(id)
  AND status = 'ACTIVE'
RETURNING id;

-- name: SetHubInstancePlacement :one
UPDATE hub_instances
SET domain = sqlc.arg(domain), channel = sqlc.arg(channel), updated_at = now()
WHERE id = sqlc.arg(id)
  AND status <> 'REVOKED'
RETURNING id;

-- name: SetHubInstanceStatus :one
UPDATE hub_instances
SET status = sqlc.arg(status), updated_at = now()
WHERE id = sqlc.arg(id)
  AND status = sqlc.arg(from_status)
RETURNING id;
