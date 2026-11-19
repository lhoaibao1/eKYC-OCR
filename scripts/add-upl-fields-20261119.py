# Adds Permate's new sub fields (owner, 2026-11-19) to the unit's report fields and maps them on VPBANK-UPL.
# usage: add-fields.py <sqlite> <project-config-json> <backup-dir>
import json, sqlite3, sys, os, shutil
db_path, cfg_path, bk = sys.argv[1:4]
os.makedirs(bk, exist_ok=True)
NEW = [
    {"key": "product_type", "label": "Loại sản phẩm (đối tác)", "kind": "text", "mask": False},
    {"key": "processing_type", "label": "Loại khách (Processing Type)", "kind": "text", "mask": False},
    {"key": "lead_status", "label": "Trạng thái hồ sơ", "kind": "text", "mask": False},
    {"key": "sub_status", "label": "Trạng thái chi tiết", "kind": "text", "mask": False},
    {"key": "los_id", "label": "Mã hồ sơ LOS", "kind": "id", "mask": False},
    {"key": "loan_account", "label": "Số tài khoản vay", "kind": "id", "mask": True},
    {"key": "disbursed_amount", "label": "Số tiền giải ngân (đối tác)", "kind": "text", "mask": False},
    {"key": "utm_campaign", "label": "UTM campaign (đối tác)", "kind": "text", "mask": False},
    {"key": "utm_content", "label": "UTM content (đối tác)", "kind": "text", "mask": False},
]
MAP = {"product_type": "sub1", "processing_type": "sub2", "lead_status": "sub3", "sub_status": "sub4", "los_id": "sub5",
       "loan_account": "sub6", "disbursed_amount": "sub7", "utm_campaign": "sub8", "utm_content": "sub9", "reason": "reject_reason"}
db = sqlite3.connect(db_path)
row = db.execute("SELECT tenant_id, value FROM tenant_setting WHERE key='lead_fields'").fetchone()
if row is None:
    sys.exit("no lead_fields row (unit uses defaults) — stop")
tenant, value = row
open(os.path.join(bk, "lead_fields.json"), "w").write(value)
fields = json.loads(value)
have = {f["key"] for f in fields}
added = [f for f in NEW if f["key"] not in have]
fields += added
assert len(fields) <= 40
db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key='lead_fields'", (json.dumps(fields, ensure_ascii=False), tenant))
db.commit()
shutil.copy(cfg_path, os.path.join(bk, os.path.basename(cfg_path)))
c = json.load(open(cfg_path))
c["lead_fields"].update(MAP)
c["note"] = c["note"].rstrip() + " Trường thêm (owner 2026-11-19, Permate thêm sub1–sub9): sub1 Loại sản phẩm, sub2 Processing Type, sub3 Trạng thái hồ sơ, sub4 Trạng thái chi tiết, sub5 Mã LOS, sub6 Số TK vay, sub7 Số tiền giải ngân, sub8 UTM campaign, sub9 UTM content; Lý do = reject_reason."
tmp = cfg_path + ".tmp"
json.dump(c, open(tmp, "w"), ensure_ascii=False, indent=2); open(tmp, "a").write("\n"); os.replace(tmp, cfg_path)
print("added fields:", [f["key"] for f in added], "| lead_fields map now:", json.load(open(cfg_path))["lead_fields"])
