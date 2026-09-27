-- name: CreateHubRelease :one
INSERT INTO hub_releases (product, version, channel, status, release_notes, compatibility, required_modules, created_by)
VALUES ('3rdvn-hub', sqlc.arg(version), sqlc.arg(channel), 'DRAFT', sqlc.arg(release_notes), sqlc.arg(compatibility), sqlc.arg(required_modules), sqlc.arg(created_by))
RETURNING id;

-- name: GetHubRelease :one
SELECT r.id, r.product, r.version, r.channel, r.status, r.release_notes, r.compatibility, r.required_modules,
    r.created_by, r.approved_by, r.published_by, r.created_at, r.approved_at, r.published_at, r.retired_at,
    cu.email AS created_email, au.email AS approved_email, pu.email AS published_email
FROM hub_releases r
LEFT JOIN users cu ON cu.id = r.created_by
LEFT JOIN users au ON au.id = r.approved_by
LEFT JOIN users pu ON pu.id = r.published_by
WHERE r.id = $1;

-- name: ListHubReleases :many
SELECT r.id, r.product, r.version, r.channel, r.status, r.release_notes, r.compatibility, r.required_modules,
    r.created_by, r.approved_by, r.published_by, r.created_at, r.approved_at, r.published_at, r.retired_at,
    cu.email AS created_email, au.email AS approved_email, pu.email AS published_email
FROM hub_releases r
LEFT JOIN users cu ON cu.id = r.created_by
LEFT JOIN users au ON au.id = r.approved_by
LEFT JOIN users pu ON pu.id = r.published_by
ORDER BY r.created_at DESC, r.version DESC;

-- name: ListPublishedHubReleases :many
SELECT version, channel, status, release_notes, published_at, required_modules
FROM hub_releases
WHERE product = '3rdvn-hub'
  AND status = 'PUBLISHED';

-- name: UpdateHubReleaseDraft :one
UPDATE hub_releases
SET version = sqlc.arg(version),
    channel = sqlc.arg(channel),
    release_notes = sqlc.arg(release_notes),
    compatibility = sqlc.arg(compatibility),
    required_modules = sqlc.arg(required_modules)
WHERE id = sqlc.arg(id)
  AND status = 'DRAFT'
RETURNING id;

-- name: MarkHubReleaseCandidate :one
UPDATE hub_releases
SET status = 'CANDIDATE'
WHERE id = $1
  AND status = 'DRAFT'
RETURNING id;

-- name: MarkHubReleaseApproved :one
UPDATE hub_releases
SET status = 'APPROVED',
    approved_by = sqlc.arg(approved_by),
    approved_at = now()
WHERE id = sqlc.arg(id)
  AND status = 'CANDIDATE'
RETURNING id;

-- name: MarkHubReleasePublished :one
UPDATE hub_releases
SET status = 'PUBLISHED',
    published_by = sqlc.arg(published_by),
    published_at = now()
WHERE id = sqlc.arg(id)
  AND status = 'APPROVED'
RETURNING id;

-- name: MarkHubReleaseRetired :one
UPDATE hub_releases
SET status = 'RETIRED',
    retired_at = now()
WHERE id = $1
  AND status = 'PUBLISHED'
RETURNING id;

