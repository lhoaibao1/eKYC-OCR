-- Campaigns hidden from HUB (owner, 2026-12-02: "Camp Tinvay CPS 2 đổi API và ẩn khỏi HUB … adv B2B những camp dưới
-- adv đó chỉ hiện trên b2b k hiện lên Hub nhé"). The Admin stack owns these and pushes them here (shadow push, shared
-- columns): campaigns.hub_hidden hides a campaign from members (existing links, postbacks and orders keep working);
-- advertisers.b2b_only is Admin's "Chỉ B2B" flag, carried only. Numbered 0032 to stay apart from Admin's 0028–0031.
-- Also ensured at startup (ensureHubHidden).
ALTER TABLE campaigns ADD COLUMN IF NOT EXISTS hub_hidden boolean NOT NULL DEFAULT false;
ALTER TABLE advertisers ADD COLUMN IF NOT EXISTS b2b_only boolean NOT NULL DEFAULT false;
