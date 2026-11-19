#!/usr/bin/env bash
# VPBank UPL (owner, 2026-11-19: "cái thời gian bị sai á, m đang lấy thời gian postback bên đó"): the order time was
# Permate's postback_time, always ~1 h after the customer's visit (and days after it for orders reported late);
# visit_time matches the HUB click to the second. Switches the project's order time and Thời gian đăng ký to
# visit_time and sets the time of the orders already in, backing them up first.
# usage: scripts/upl-order-time-visit-20261119.sh <env-file> <project-config-json> <backup-dir>
set -euo pipefail
ENVF=$1; CFG=$2; BK=$3
set -a; . "$ENVF"; set +a
mkdir -p "$BK"
python3 - "$CFG" "$BK" <<'PY'
import json, os, shutil, sys
cfg, bk = sys.argv[1:3]
shutil.copy(cfg, os.path.join(bk, os.path.basename(cfg)))
c = json.load(open(cfg))
c["sync"]["api"]["time_field"] = "visit_time"
c["lead_fields"]["lead_time"] = "visit_time"
c["note"] = c["note"].rstrip() + " Thời gian đơn = visit_time (owner 2026-11-19: postback_time luôn trễ ~1 giờ, có đơn trễ nhiều ngày)."
tmp = cfg + ".tmp"
json.dump(c, open(tmp, "w"), ensure_ascii=False, indent=2); open(tmp, "a").write("\n"); os.replace(tmp, cfg)
print("config: time_field", c["sync"]["api"]["time_field"], "| lead_time", c["lead_fields"]["lead_time"])
PY
psql "$DATABASE_URL" -X -A -c "COPY (SELECT c.id, c.created_at FROM conversions c JOIN campaigns cp ON cp.id = c.campaign_id WHERE cp.slug = 'VPBANK-UPL') TO STDOUT WITH CSV" > "$BK/created_at.csv"
psql "$DATABASE_URL" -X -v ON_ERROR_STOP=1 <<'SQL'
UPDATE conversions c SET created_at = ((c.metadata::jsonb#>>'{params,visit_time}')::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh')
FROM campaigns cp
WHERE cp.id = c.campaign_id AND cp.slug = 'VPBANK-UPL'
  AND c.metadata::jsonb#>>'{params,visit_time}' ~ '^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d'
  AND c.created_at IS DISTINCT FROM ((c.metadata::jsonb#>>'{params,visit_time}')::timestamp AT TIME ZONE 'Asia/Ho_Chi_Minh');
SQL
echo "Xong. Backup: $BK"
