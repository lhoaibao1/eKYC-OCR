-- The query string a click arrived with (owner, 2026-11-18: Dinos sent ?s1=…&s2=… and nobody could see it without the
-- server log). Shown in Đối soát → Nhật ký → Lượt click. Also ensured at startup (ensureClickRawQuery).
ALTER TABLE clicks ADD COLUMN IF NOT EXISTS raw_query text NOT NULL DEFAULT '';
