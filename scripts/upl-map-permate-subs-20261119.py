# VPBank UPL (owner, 2026-11-19: "map các trường nhà permate vào nhà mình để tương ứng"): undo the 9 extra report
# fields and their columns (restored from the backups taken when they were added), map Permate onto the unit's own
# fields — Trạng thái phía đối tác ← sub4 (Sub Status), Lý do ← reject_reason — and read the order status by sub4
# (group field): SUCCESS_DISB → Đã giải ngân, REJECTED_* / CANCELED_REGISTER → Từ chối, TEMP → Chờ (TEMP with Permate
# status 2 stays Từ chối). Orders without sub4 keep Permate's status 0/1/2.
# usage: upl-map-permate-subs-20261119.py <sqlite> <project-config-json> <fields-backup-dir> <cols-backup-dir> <project-id> <out-backup-dir>
import json, sqlite3, sys, os, shutil
db_path, cfg_path, fields_bk, cols_bk, project, bk = sys.argv[1:7]
os.makedirs(bk, exist_ok=True)
db = sqlite3.connect(db_path)
def setting(key):
    return db.execute("SELECT tenant_id, value FROM tenant_setting WHERE key=?", (key,)).fetchone()
# 1. report fields + saved columns back to what they were before 2026-11-19
tenant, cur = setting("lead_fields")
open(os.path.join(bk, "lead_fields.now.json"), "w").write(cur)
orig = open(os.path.join(fields_bk, "lead_fields.json")).read()
db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key='lead_fields'", (orig, tenant))
for key in ("columns:conversions", "columns:conversions:member"):
    f = os.path.join(cols_bk, key.replace(":", "_") + ".json")
    if os.path.exists(f):
        t, now = setting(key)
        open(os.path.join(bk, key.replace(":", "_") + ".now.json"), "w").write(now)
        db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key=?", (open(f).read(), t, key))
# 3. the project's status map (web side): sub4 values onto the unit's statuses
key = "project_status_map:" + project
row = setting(key)
if row is None:  # never opened on this copy: start from Permate's own 0/1/2 as Prod has it
    row = (tenant, json.dumps({"group_field": "", "map": {"0": "pending", "1": "da_giai_ngan", "2": "rejected", "pending": "cho_xu_ly"}}))
    db.execute("INSERT INTO tenant_setting(tenant_id, key, value) VALUES (?,?,?)", (row[0], key, row[1]))
t, raw = row
open(os.path.join(bk, "project_status_map.now.json"), "w").write(raw)
m = json.loads(raw)
m["group_field"] = "sub4"
m["map"].update({"SUCCESS_DISB": "da_giai_ngan", "REJECTED_INIT": "rejected", "REJECTED_LIMIT": "rejected",
                 "CANCELED_REGISTER": "rejected", "TEMP": "pending", "TEMP · 2": "rejected"})
db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key=?", (json.dumps(m, ensure_ascii=False), t, key))
db.commit()
# 2. the project's config: own fields only, group field sub4
shutil.copy(cfg_path, os.path.join(bk, os.path.basename(cfg_path)))
c = json.load(open(cfg_path))
for k in ("product_type", "processing_type", "lead_status", "sub_status", "los_id", "loan_account", "disbursed_amount", "utm_campaign", "utm_content"):
    c["lead_fields"].pop(k, None)
c["lead_fields"]["partner_status"] = "sub4"
c["lead_fields"]["reason"] = "reject_reason"
c["statuses"]["group_field"] = "sub4"
have = {v["value"] for v in c["statuses"]["values"]}
for v, label in (("SUCCESS_DISB", "Approved — giải ngân thành công (sub4)"), ("REJECTED_INIT", "Rejected — từ chối hồ sơ (sub4)"),
                 ("REJECTED_LIMIT", "Rejected — từ chối hạn mức (sub4)"), ("CANCELED_REGISTER", "Rejected — khách hủy đăng ký (sub4)"),
                 ("TEMP", "Pending — hồ sơ tạm (sub4)"), ("TEMP · 2", "Rejected — hồ sơ tạm, Permate đã từ chối")):
    if v not in have:
        c["statuses"]["values"].append({"value": v, "label": label})
note = c["note"]
i = note.find(" Trường thêm (owner 2026-11-19")
if i >= 0:
    note = note[:i]
c["note"] = note.rstrip() + " Permate sub1–sub9 (owner 2026-11-19): Trạng thái phía đối tác = sub4 (Sub Status); trạng thái đơn theo sub4 (group_field): SUCCESS_DISB → Đã giải ngân, REJECTED_* / CANCELED_REGISTER → Từ chối, TEMP → Chờ (TEMP + status 2 → Từ chối); đơn chưa có sub4 theo status 0/1/2. Lý do = reject_reason. Các sub khác xem ở Tham số đối tác."
tmp = cfg_path + ".tmp"
json.dump(c, open(tmp, "w"), ensure_ascii=False, indent=2); open(tmp, "a").write("\n"); os.replace(tmp, cfg_path)
print("lead_fields:", [f["key"] for f in json.loads(setting("lead_fields")[1])])
print("map:", json.loads(setting(key)[1]))
print("config lead_fields:", c["lead_fields"], "| group_field:", c["statuses"]["group_field"])
