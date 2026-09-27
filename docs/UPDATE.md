# Update

Status: IMPLEMENTED. Real UAT moved `1.0.0` to `1.0.1` with a process restart. The release-readiness check applies the signed `3rdvn-hub-1.0.1.tar.gz` built from tag `v1.0.1` on an isolated previous-version tree. It does not publish PARTNER and it does not update a partner machine. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

## What a customer sees

3RDVN HUB → Hệ thống → Cập nhật (`/app/update`).

The screen shows the current version, the one release the policy allows, the channel, the license status, and the release notes. It has Kiểm tra cập nhật and Cập nhật. It does not show a download URL, a checksum, a signature, a storage path, or Control.

Customer states used by the screen: Đang kiểm tra, Đã có bản mới, Đã là phiên bản mới nhất, Không thể kiểm tra, Giấy phép không cho phép cập nhật, Đang cập nhật, Cập nhật thành công, Cập nhật thất bại, Đã khôi phục phiên bản trước.

Đang tải, Đang xác minh, Đang sao lưu, and Đang kiểm tra hệ thống happen inside the one update request. The browser does not pretend those steps are separate round-trips.

## Server path

`GET /api/v1/tenant/update` and `POST /api/v1/tenant/update` use the tenant session. The server picks the newest `hub_instances` row for that tenant. A real customer install has one. The development database can hold many; the newest registration wins. The client cannot pass a tenant id, channel, or release id.

POST refuses to run when `HUB_INSTALL_ROOT` is empty (`update execution is not configured`). An empty root is how this development tree avoids writing over `/opt/3rdvn-affiliate-saas`.

The same policy as `GET /api/v1/open/instance/update-policy` chooses the release. The bytes come from `GET /api/v1/open/instance/update-download`, which an installation calls with its API license. That response is authenticated streaming. It is not a permanent public URL. The API license is a header, never a query parameter.

Before a byte is installed, the server recomputes SHA-256 and verifies the Ed25519 signature. A mismatch returns 409 and does not start an install.

## Engine

`backend/internal/updater` applies a package only to `HUB_INSTALL_ROOT`:

1. Reject a bad checksum, signature, archive, or `hub/VERSION` that is not the release version.
2. Reject a lower `hub/SCHEMA` than `data/schema-version` (`schema_downgrade`) and a higher one (`migration_required`). It does not run migrations.
3. Copy `VERSION` and `app/` to `backup/<previous>`. It does not copy `data/` or `config/`.
4. Replace only `VERSION` and `app/`.
5. If `app/FAIL_HEALTH` exists, restore the backup.

Customer files under `data/` and `config/` stay in place. Archives that contain `hub/data` or `hub/config` are skipped, not extracted.

## Health check — implemented vs not

IMPLEMENTED in UAT when `HUB_HEALTH_CMD` is set: the command stops the install process, starts `backend/cmd/hub`, and requires `GET /healthz` plus `GET /essential`. `/healthz` pings PostgreSQL, checks the license file, calls update-policy, and returns 503 if `app/FAIL_HEALTH` exists. The harness still uses the file marker when `HUB_HEALTH_CMD` is empty.

NOT IMPLEMENTED: a fleet supervisor, systemd unit install, and calling health on a partner machine. The origin `180.93.32.170` was not changed.

## History

`hub_update_history` stores instance, previous version, target version, release, artifact, start, finish, result, failure reason, and rollback result. It does not store the package. 3RDVN CONTROL shows the list on the instance screen. A tenant user cannot read that Control route.

## What was verified where

| Gate | State |
|---|---|
| Test harness | `go test`. Empty `HUB_HEALTH_CMD` uses `app/FAIL_HEALTH` only. |
| Real UAT | This host, `127.0.0.1:3410` API, `3411` worker, `3412` Nuxt, `3422` install process, database `3rdvn_affiliate_saas_uat`. Not `app.3rdvn.io.vn`. |
| Production | Not deployed. `3rdvn_affiliate_saas_dev` was not migrated. |
| Partner release | Not released. |

UAT moved `1.0.0` to `1.0.1` with a real process restart. Package `1.0.3` failed HTTP health and rolled back to `1.0.1`. A closed download did not change `VERSION`. A kill after `.updating` is restored from `backup/` on the next apply.

