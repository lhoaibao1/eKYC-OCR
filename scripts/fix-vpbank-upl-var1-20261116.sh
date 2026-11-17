#!/usr/bin/env bash
# VPBank UPL (Permate, pmrevo pm_cid=1ca734a1555549dfba50): Permate returns only var1 — aff_sub, var2, var3 and
# unique_id come back empty (checked 2026-11-16 on every order since the 13/11 link change). So the HUB click id goes
# in var1 (owner, 2026-11-16: "đảm bảo đơn từ Permate sẽ không bị mất publisher nữa"); config/projects/VPBANK-UPL.json
# already reads the click id from var1. Changes the link on Prod (Postgres campaigns + SQLite campaign_content),
# backing both up first. Run once, from the repo root, with the owner's go-ahead:  scripts/fix-vpbank-upl-var1-20261116.sh
set -euo pipefail
cd "$(dirname "$0")/.."
set -a; . ./.env; set +a
BK=data/backup-upl-20261116; mkdir -p "$BK"
OLD='https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50&var1=3RDHubVietnam&var2={click_id}&var3={member_code}&utm_source={utm_source}&utm_medium={utm_medium}&utm_campaign={utm_campaign}&utm_content={utm_content}&utm_term={utm_term}'
NEW='https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50&var1={click_id}&var2={click_id}&var3={member_code}&utm_source={utm_source}&utm_medium={utm_medium}&utm_campaign={utm_campaign}&utm_content={utm_content}&utm_term={utm_term}'
psql "$DATABASE_URL" -X -A -c "COPY (SELECT id, destination_url FROM campaigns WHERE slug='VPBANK-UPL') TO STDOUT WITH CSV" > "$BK/campaign.csv"
cp data/hub.sqlite "$BK/hub.sqlite"
# psql expands :'var' only in SQL read from stdin or a file, not in -c.
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 -v old="$OLD" -v new="$NEW" <<'SQL'
UPDATE campaigns SET destination_url = :'new', updated_at = now() WHERE slug='VPBANK-UPL' AND destination_url = :'old';
SQL
python3 - "$OLD" "$NEW" <<'PY'
import sqlite3, sys
db = sqlite3.connect("data/hub.sqlite")
n = db.execute("UPDATE campaign_content SET destination_url = ? WHERE destination_url = ?", (sys.argv[2], sys.argv[1])).rowcount
db.commit()
print("campaign_content:", n)
PY
echo "Xong. Backup: $BK. Link mới: var1={click_id}"
