ALTER TABLE hub_releases
    ADD COLUMN required_modules text[] NOT NULL DEFAULT '{}';
