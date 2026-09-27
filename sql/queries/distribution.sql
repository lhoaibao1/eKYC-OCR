-- name: CreateHubArtifact :one
INSERT INTO hub_artifacts (
    release_id, filename, size_bytes, checksum_algorithm, checksum, storage_key,
    signature_algorithm, signature_key_id, signature
) VALUES (
    sqlc.arg(release_id), sqlc.arg(filename), sqlc.arg(size_bytes), 'sha256', sqlc.arg(checksum), sqlc.arg(storage_key),
    'ed25519', sqlc.arg(signature_key_id), sqlc.arg(signature)
)
RETURNING id;

-- name: GetHubArtifactByRelease :one
SELECT id, release_id, filename, size_bytes, checksum_algorithm, checksum, storage_key,
    signature_algorithm, signature_key_id, signature, created_at
FROM hub_artifacts
WHERE release_id = $1;

-- name: GetPublishedReleaseVersion :one
SELECT id, version, channel, release_notes, compatibility, required_modules, published_at
FROM hub_releases
WHERE product = '3rdvn-hub'
  AND status = 'PUBLISHED'
  AND channel = sqlc.arg(channel)
  AND version = sqlc.arg(version);

-- name: InsertHubUpdate :one
INSERT INTO hub_update_history (
    instance_id, previous_version, target_version, release_id, artifact_id, result
) VALUES (
    sqlc.arg(instance_id), sqlc.arg(previous_version), sqlc.arg(target_version),
    sqlc.arg(release_id), sqlc.arg(artifact_id), 'running'
)
RETURNING id;

-- name: FinishHubUpdate :exec
UPDATE hub_update_history
SET completed_at = now(),
    result = sqlc.arg(result),
    failure_reason = sqlc.arg(failure_reason),
    rollback_result = sqlc.arg(rollback_result)
WHERE id = sqlc.arg(id);

-- name: ListHubUpdatesByInstance :many
SELECT id, instance_id, previous_version, target_version, release_id, artifact_id,
    started_at, completed_at, result, failure_reason, rollback_result
FROM hub_update_history
WHERE instance_id = $1
ORDER BY started_at DESC
LIMIT 50;
