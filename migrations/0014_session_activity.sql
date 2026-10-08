-- Idle sign-out: the last time a person was at the screen. Also added at runtime when missing.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_seen_at timestamptz NOT NULL DEFAULT now();
