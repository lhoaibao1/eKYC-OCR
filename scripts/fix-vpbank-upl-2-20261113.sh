#!/usr/bin/env bash
# Second part of the VPBank UPL fix (owner, 2026-11-13). Run:  bash /opt/3rdvn-affiliate-saas/scripts/fix-vpbank-upl-2-20261113.sh
# 1) Two orders (17945575383253940, 17945575383270262) became "approved" while the UPL status map briefly had
#    0 = approved; Permate still says 0 = pending, and the sync may not move approved back ("illegal status
#    transition"). Put them back to pending — only if nothing was booked on them (no earnings, no ledger, not on a
#    member statement). The status history trigger records the change.
# 2) UPL link: member code in var3, click id in var2 (Permate shows/returns var1..var10, not aff_sub/click_sub).
# Backups first. Safe to run twice.
set -euo pipefail
cd /opt/3rdvn-affiliate-saas
set -a; . ./.env; set +a
BK=/opt/3rdvn-affiliate-saas/data/backup-upl-20261113-2
mkdir -p "$BK"
CAMP=$(psql "$DATABASE_URL" -Atc "SELECT id FROM campaigns WHERE slug='VPBANK-UPL'")
[ -n "$CAMP" ] || { echo "Không thấy chiến dịch VPBANK-UPL"; exit 1; }
psql "$DATABASE_URL" -Atc "\copy (SELECT * FROM conversions WHERE campaign_id='$CAMP') TO '$BK/conversions.csv' CSV HEADER"
psql "$DATABASE_URL" -Atc "\copy (SELECT id, destination_url FROM campaigns WHERE id='$CAMP') TO '$BK/campaign.csv' CSV HEADER"
python3 -c "import sqlite3; s=sqlite3.connect('data/hub.sqlite', timeout=10); b=sqlite3.connect('$BK/hub.sqlite'); s.backup(b)"

echo "== 1) Đưa 2 đơn mã Permate 0 về Chờ duyệt"
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -v camp="$CAMP" <<'SQL'
BEGIN;
UPDATE conversions v
   SET status = 'pending', approved_at = NULL, updated_at = now()
 WHERE v.campaign_id = :'camp'
   AND v.external_order_id IN ('17945575383253940','17945575383270262')
   AND v.status = 'approved'
   AND coalesce(v.metadata::jsonb #>> '{params,status}', '') = '0'
   AND NOT EXISTS (SELECT 1 FROM earnings e WHERE e.conversion_id = v.id)
   AND NOT EXISTS (SELECT 1 FROM ledger_entries l WHERE l.conversion_id = v.id)
   AND NOT EXISTS (SELECT 1 FROM member_statement_items i WHERE i.conversion_id = v.id);
COMMIT;
SQL

echo "== 2) Link UPL: var2={click_id}, var3={member_code}"
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -v camp="$CAMP" <<'SQL'
UPDATE campaigns
   SET destination_url = 'https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50&var1=3RDHubVietnam&var2={click_id}&var3={member_code}&utm_source={utm_source}&utm_medium={utm_medium}&utm_campaign={utm_campaign}&utm_content={utm_content}&utm_term={utm_term}',
       updated_at = now()
 WHERE id = :'camp' AND destination_url LIKE 'https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50%';
SQL
python3 - "$CAMP" <<'PY'
import sqlite3, sys
url = "https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50&var1=3RDHubVietnam&var2={click_id}&var3={member_code}&utm_source={utm_source}&utm_medium={utm_medium}&utm_campaign={utm_campaign}&utm_content={utm_content}&utm_term={utm_term}"
db = sqlite3.connect("data/hub.sqlite", timeout=10)
n = db.execute("UPDATE campaign_content SET destination_url = ? WHERE campaign_id = ? AND destination_url LIKE 'https://pmrevo.com/ql?pm_cid=1ca734a1555549dfba50%'", (url, sys.argv[1])).rowcount
db.commit(); print("campaign_content:", n)
PY

echo "== Kết quả"
psql "$DATABASE_URL" -Atc "SELECT v.external_order_id, v.status, coalesce(p.name,'(chưa gán)') FROM conversions v LEFT JOIN publishers p ON p.id = v.publisher_id WHERE v.campaign_id='$CAMP' ORDER BY 1"
psql "$DATABASE_URL" -Atc "SELECT destination_url FROM campaigns WHERE id='$CAMP'"
echo "Xong. Sao lưu ở $BK."
