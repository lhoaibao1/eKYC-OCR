#!/usr/bin/env python3
"""Apply Admin's SQLite + config bundle to HUB (owner, 2026-12-01: "có, đảo chiều luôn cho adv, dự án, chiến dịch").

Admin (the shadow stack B) is the source of advertisers, projects and campaigns. `bin/api shadow-push --lite-out FILE`
on B writes a JSON bundle of Admin's advertiser_profile / campaign_offer / campaign_content rows, the project settings
the "Dự án & đồng bộ" pages edit (tenant_setting) and config/projects/*.json. A script on the old VPS fetches that
file and runs this one:

    python3 scripts/shadow-apply-lite.py BUNDLE HUB_SQLITE HUB_CONFIG_PROJECTS_DIR

- Rows are upserted by primary key (only columns both sides have, only rows that differ) in ONE short transaction
  (busy_timeout 5000, HUB's journal mode untouched). Nothing is ever deleted.
- tenant_setting keys are upserted by (tenant_id, key). partner_sync:* keeps HUB's own last_run / last_note (HUB's
  sync writes them); project_status_map:* keeps the partner statuses only HUB's map has (Admin's entries win).
- Config files are written only when their content differs, through a temp file + rename, keeping the file's mode
  and owner (a new file takes the folder's owner and mode 0644).
- A malformed bundle, or one made more than 2 minutes ago, exits non-zero before anything is written.
- Version 2 (owner, 2026-12-09: "Sửa được cả hai bên") adds "ops", Admin's changes to people: not applied here —
  scripts/shadow-lite-pull hands them to `bin/api admin-apply` (HUB's own logic) after this script.
Prints one summary line. Python 3 standard library only.
"""

import base64
import datetime
import json
import os
import re
import sqlite3
import sys
import tempfile

MAX_AGE = 120  # seconds
TABLES = ("advertiser_profile", "campaign_offer", "campaign_content")
SETTING_PREFIXES = ("postback_parameters:", "lead_field_map:", "postback_macro_catalog:", "project_billing:",
                    "project_report:", "report_import_map:", "partner_sync:", "project_status_map:")
FILE_NAME = re.compile(r"^[A-Za-z0-9][A-Za-z0-9._-]*\.json$")
IDENT = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*$")


class Bad(Exception):
    pass


def value(v):
    if isinstance(v, dict):
        if set(v) != {"$b64"} or not isinstance(v["$b64"], str):
            raise Bad("giá trị lạ trong gói")
        return base64.b64decode(v["$b64"], validate=True)
    if v is None or isinstance(v, (str, int, float)) and not isinstance(v, bool):
        return v
    raise Bad("giá trị lạ trong gói")


def load(path):
    """Read and check the whole bundle; nothing is written before this returns."""
    try:
        with open(path, "rb") as f:
            b = json.load(f)
    except (OSError, ValueError) as e:
        raise Bad("không đọc được gói: %s" % e)
    if not isinstance(b, dict) or b.get("version") not in (1, 2):
        raise Bad("gói không đúng phiên bản")
    try:
        made = datetime.datetime.strptime(b["made_at"], "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=datetime.timezone.utc)
    except (KeyError, TypeError, ValueError):
        raise Bad("gói thiếu made_at")
    age = (datetime.datetime.now(datetime.timezone.utc) - made).total_seconds()
    if age > MAX_AGE:
        raise Bad("gói đã cũ %d giây (tối đa %d)" % (age, MAX_AGE))
    if age < -MAX_AGE:
        raise Bad("gói có giờ tạo ở tương lai")
    tables = b.get("tables")
    settings = b.get("settings")
    files = b.get("project_files")
    if not isinstance(tables, dict) or not isinstance(settings, list) or not isinstance(files, dict):
        raise Bad("gói thiếu tables / settings / project_files")
    out_tables = {}
    for name, t in tables.items():
        if name not in TABLES:
            raise Bad("bảng lạ trong gói: %s" % name)
        if not isinstance(t, dict):
            raise Bad("bảng %s hỏng" % name)
        cols, pk, rows = t.get("columns"), t.get("pk"), t.get("rows")
        if not (isinstance(cols, list) and cols and all(isinstance(c, str) and IDENT.match(c) for c in cols)):
            raise Bad("cột của %s hỏng" % name)
        if not (isinstance(pk, list) and pk and all(c in cols for c in pk)):
            raise Bad("khóa chính của %s hỏng" % name)
        if not isinstance(rows, list):
            raise Bad("dòng của %s hỏng" % name)
        out_rows = []
        for r in rows:
            if not isinstance(r, list) or len(r) != len(cols):
                raise Bad("một dòng của %s hỏng" % name)
            out_rows.append([value(v) for v in r])
        out_tables[name] = (cols, pk, out_rows)
    out_settings = []
    for st in settings:
        if not (isinstance(st, dict) and all(isinstance(st.get(k), str) for k in ("tenant_id", "key", "value"))):
            raise Bad("cài đặt hỏng")
        if not st["key"].startswith(SETTING_PREFIXES):
            raise Bad("khóa cài đặt lạ: %s" % st["key"])
        out_settings.append((st["tenant_id"], st["key"], st["value"]))
    for name, content in files.items():
        if not FILE_NAME.match(name) or not isinstance(content, str):
            raise Bad("file cấu hình lạ: %s" % name)
        try:
            json.loads(content)
        except ValueError:
            raise Bad("file cấu hình %s không phải JSON" % name)
    return out_tables, out_settings, files


def same_json(a, b):
    """The same setting written another way (key order, spacing): not a change. A rewrite would touch HUB's SQLite,
    which pushes a new snapshot to Admin, which pushes the bundle back — a loop (2026-12-01)."""
    try:
        return json.loads(a) == json.loads(b)
    except (TypeError, ValueError):
        return False


def merge_sync(admin, hub):
    """Admin's partner_sync config with HUB's own last run / note."""
    try:
        a = json.loads(admin)
        h = json.loads(hub) if hub is not None else {}
    except ValueError:
        return admin
    if not isinstance(a, dict) or not isinstance(h, dict):
        return admin
    for k in ("last_run", "last_note"):
        if k in h:
            a[k] = h[k]
        else:
            a.pop(k, None)
    return json.dumps(a, ensure_ascii=False, separators=(",", ":"))


def merge_status(admin, hub):
    """Admin's status map; partner values only HUB's map has are kept."""
    if hub is None:
        return admin
    try:
        a = json.loads(admin)
        h = json.loads(hub)
    except ValueError:
        return admin
    if not isinstance(a, dict) or not isinstance(h, dict):
        return admin
    amap = a.get("map") if isinstance(a.get("map"), dict) else {}
    hmap = h.get("map") if isinstance(h.get("map"), dict) else {}
    extra = {k: v for k, v in hmap.items() if k not in amap}
    if not extra and (a.get("group_field") or not h.get("group_field")):
        return admin
    amap.update(extra)
    a["map"] = amap
    if not a.get("group_field") and h.get("group_field"):
        a["group_field"] = h["group_field"]
    return json.dumps(a, ensure_ascii=False, separators=(",", ":"))


def q(name):
    return '"' + name.replace('"', '""') + '"'


def apply_db(db_path, tables, settings):
    if not os.path.isfile(db_path):
        raise Bad("không thấy file SQLite HUB: %s" % db_path)
    con = sqlite3.connect(db_path, timeout=5.0, isolation_level=None)
    try:
        con.execute("PRAGMA busy_timeout = 5000")
        con.execute("BEGIN IMMEDIATE")
        counts = {"insert": 0, "update": 0, "same": 0, "skip_tables": []}
        for name, (cols, pk, rows) in tables.items():
            info = con.execute("SELECT name, pk FROM pragma_table_info(?)", (name,)).fetchall()
            if not info:
                counts["skip_tables"].append(name)
                continue
            have = {r[0] for r in info}
            hub_pk = [r[0] for r in sorted((r for r in info if r[1] > 0), key=lambda r: r[1])]
            if not hub_pk or any(c not in cols for c in hub_pk):
                counts["skip_tables"].append(name)
                continue
            shared = [c for c in cols if c in have]
            idx = {c: i for i, c in enumerate(cols)}
            rest = [c for c in shared if c not in hub_pk]
            where = " AND ".join(q(c) + " IS ?" for c in hub_pk)
            sel = "SELECT " + ", ".join(q(c) for c in shared) + " FROM " + q(name) + " WHERE " + where
            ins = "INSERT INTO " + q(name) + " (" + ", ".join(q(c) for c in shared) + ") VALUES (" + ", ".join("?" for _ in shared) + ")"
            upd = ("UPDATE " + q(name) + " SET " + ", ".join(q(c) + " = ?" for c in rest) + " WHERE " + where) if rest else None
            for r in rows:
                key = [r[idx[c]] for c in hub_pk]
                want = [r[idx[c]] for c in shared]
                cur = con.execute(sel, key).fetchone()
                if cur is None:
                    con.execute(ins, want)
                    counts["insert"] += 1
                elif list(cur) != want:
                    if upd:
                        con.execute(upd, [r[idx[c]] for c in rest] + key)
                    counts["update"] += 1
                else:
                    counts["same"] += 1
        s_ins = s_upd = 0
        for tenant, key, val in settings:
            row = con.execute("SELECT value FROM tenant_setting WHERE tenant_id = ? AND key = ?", (tenant, key)).fetchone()
            cur = row[0] if row else None
            if key.startswith("partner_sync:"):
                val = merge_sync(val, cur)
            elif key.startswith("project_status_map:"):
                val = merge_status(val, cur)
            if cur is None:
                con.execute("INSERT INTO tenant_setting (tenant_id, key, value) VALUES (?, ?, ?)", (tenant, key, val))
                s_ins += 1
            elif cur != val and not same_json(cur, val):
                con.execute("UPDATE tenant_setting SET value = ? WHERE tenant_id = ? AND key = ?", (val, tenant, key))
                s_upd += 1
        con.execute("COMMIT")
        counts["s_insert"], counts["s_update"] = s_ins, s_upd
        return counts
    except BaseException:
        if con.in_transaction:
            con.execute("ROLLBACK")
        raise
    finally:
        con.close()


def apply_files(cfg_dir, files):
    if not os.path.isdir(cfg_dir):
        raise Bad("không thấy thư mục cấu hình HUB: %s" % cfg_dir)
    written = 0
    dst = os.stat(cfg_dir)
    for name in sorted(files):
        data = files[name].encode("utf-8")
        path = os.path.join(cfg_dir, name)
        try:
            with open(path, "rb") as f:
                if f.read() == data:
                    continue
            st = os.stat(path)
            mode, uid, gid = st.st_mode & 0o7777, st.st_uid, st.st_gid
        except FileNotFoundError:
            mode, uid, gid = 0o644, dst.st_uid, dst.st_gid
        fd, tmp = tempfile.mkstemp(prefix="." + name + ".", dir=cfg_dir)
        try:
            with os.fdopen(fd, "wb") as f:
                f.write(data)
                f.flush()
                os.fsync(f.fileno())
            os.chmod(tmp, mode)
            try:
                os.chown(tmp, uid, gid)
            except PermissionError:
                pass  # not root: the file stays this user's
            os.replace(tmp, path)
        except BaseException:
            try:
                os.unlink(tmp)
            except FileNotFoundError:
                pass
            raise
        written += 1
    return written


def main(argv):
    if len(argv) != 4:
        print("cách dùng: shadow-apply-lite.py GOI.json HUB.sqlite THU_MUC_config/projects", file=sys.stderr)
        return 2
    try:
        tables, settings, files = load(argv[1])
        c = apply_db(argv[2], tables, settings)
        n = apply_files(argv[3], files)
    except Bad as e:
        print("shadow-apply-lite: lỗi: %s" % e, file=sys.stderr)
        return 1
    except sqlite3.Error as e:
        print("shadow-apply-lite: lỗi SQLite: %s" % e, file=sys.stderr)
        return 1
    skipped = (", bỏ bảng " + ", ".join(c["skip_tables"])) if c["skip_tables"] else ""
    print("shadow-apply-lite: dòng thêm %d, sửa %d, giữ %d; cài đặt thêm %d, sửa %d; file cấu hình ghi %d/%d%s"
          % (c["insert"], c["update"], c["same"], c["s_insert"], c["s_update"], n, len(files), skipped))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
