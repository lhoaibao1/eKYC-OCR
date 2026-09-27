CREATE TABLE hub_update_history (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    instance_id uuid NOT NULL REFERENCES hub_instances (id) ON DELETE CASCADE,
    previous_version text NOT NULL,
    target_version text NOT NULL,
    release_id uuid REFERENCES hub_releases (id) ON DELETE SET NULL,
    artifact_id uuid REFERENCES hub_artifacts (id) ON DELETE SET NULL,
    started_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    result text NOT NULL CHECK (result IN ('running', 'succeeded', 'failed', 'rolled_back', 'rollback_failed')),
    failure_reason text NOT NULL DEFAULT '',
    rollback_result text NOT NULL DEFAULT ''
);

CREATE INDEX hub_update_history_instance_idx ON hub_update_history (instance_id, started_at DESC);
