CREATE TABLE hub_artifacts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    release_id uuid NOT NULL UNIQUE REFERENCES hub_releases (id) ON DELETE CASCADE,
    filename text NOT NULL,
    size_bytes bigint NOT NULL CHECK (size_bytes > 0),
    checksum_algorithm text NOT NULL CHECK (checksum_algorithm = 'sha256'),
    checksum text NOT NULL CHECK (checksum ~ '^[a-f0-9]{64}$'),
    storage_key text NOT NULL UNIQUE CHECK (storage_key <> '' AND position('/' IN storage_key) = 0 AND position('..' IN storage_key) = 0),
    signature_algorithm text NOT NULL CHECK (signature_algorithm = 'ed25519'),
    signature_key_id text NOT NULL CHECK (signature_key_id <> ''),
    signature text NOT NULL CHECK (signature <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (filename <> '' AND position('/' IN filename) = 0 AND position('\\' IN filename) = 0)
);
