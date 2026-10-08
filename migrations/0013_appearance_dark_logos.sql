-- Logo variants for dark mode, plus the collapsed-sidebar mark that was first added by hand.
-- The API also adds these at start-up (ensureAppearanceColumns), so every statement is idempotent.
ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_mark_url text NOT NULL DEFAULT '';
ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_logo_dark_url text NOT NULL DEFAULT '';
ALTER TABLE install_appearance ADD COLUMN IF NOT EXISTS sidebar_mark_dark_url text NOT NULL DEFAULT '';
