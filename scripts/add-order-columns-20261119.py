# Adds the new report-field columns to the unit's saved column choice of Đơn hàng (owner, 2026-11-19: "bên hub vẫn có
# cái có cái ko … rà soát lại cho khớp hết"). usage: add-cols.py <sqlite> <backup-dir>
import json, sqlite3, sys, os, time
db_path, bk = sys.argv[1:3]
os.makedirs(bk, exist_ok=True)
ADMIN = ["lf_product_type", "lf_processing_type", "lf_lead_status", "lf_sub_status", "lf_los_id", "lf_loan_account", "lf_disbursed_amount", "lf_utm_campaign", "lf_utm_content", "lf_reason"]
MEMBER = ["lf_lead_status", "lf_sub_status", "lf_reason"]  # members: why their own order stands where it does
db = sqlite3.connect(db_path)
for key, add in (("columns:conversions", ADMIN), ("columns:conversions:member", MEMBER)):
    row = db.execute("SELECT tenant_id, value FROM tenant_setting WHERE key=?", (key,)).fetchone()
    if not row:
        print(key, "not saved — defaults already show every field"); continue
    tenant, value = row
    open(os.path.join(bk, key.replace(":", "_") + ".json"), "w").write(value)
    cols = json.loads(value)
    # after the last lf_ column the unit already shows, else at the end
    at = max([i for i, c in enumerate(cols) if c.startswith("lf_")], default=len(cols) - 1) + 1
    new = [c for c in add if c not in cols]
    cols[at:at] = new
    db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key=?", (json.dumps(cols), tenant, key))
    db.execute("UPDATE tenant_setting SET value=? WHERE tenant_id=? AND key=?", (str(int(time.time())), tenant, key + ":at"))
    print(key, "+", new)
db.commit()
