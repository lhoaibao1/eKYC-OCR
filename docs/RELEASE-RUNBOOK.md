# 3RDVN HUB release runbook

Status: operational. This runbook is how 3RDVN produces, checks, and later publishes **3RDVN HUB**. It does not publish a partner release by itself.

The UAT-verified product version is **1.0.1**. Git tag `v1.0.1` is that source revision. Do not invent another number for the same tested tree.

## Environments

| Name | What it is | What to do |
|---|---|---|
| UAT | Official validation on this host. Database `3rdvn_affiliate_saas_uat`. Install trees under `/opt/3rdvn-uat`. | Exercise the lifecycle. Not a customer. |
| INTERNAL | Release channel for 3RDVN engineering. | May be published on the official installation. Not a partner release. |
| DEMO | A build 3RDVN chooses to demonstrate. | Not a partner release. Not `affhub_demo`. |
| PARTNER | The only channel a customer installation may register. | Publish only after a person approves it. |
| PRODUCTION | The origin in [DOMAIN-MAPPING.md](DOMAIN-MAPPING.md). This sandbox is not that host. | Do not deploy, restart, or migrate from this runbook. |

`app.3rdvn.io.vn` is the development hostname. A deploy there is not a partner release.

## What is not in Git

Production secrets, API license secrets, the Ed25519 private key, `.env`, local databases, UAT runtime data, artifact storage, backups, logs, `node_modules`, and customer files. The private key used for UAT signing stays at `SIGNING_PRIVATE_KEY_FILE` on the official installation, mode `0600`. It is not in the source tree and not in the package.

## Create a release package

From a clean checkout of the tag:

1. Build `backend/cmd/api`, `worker/cmd/worker`, `backend/cmd/hub`, `backend/cmd/install`, and `backend/cmd/migrate`.
2. Build the HUB UI (`frontend` `nuxt build`) and confirm it compiles. The signed archive does not explode `.output`: the updater rejects archives with more than 200 entries.
3. Pack only the customer payload. Layout:

```
hub/VERSION
hub/SCHEMA
hub/app/BUILD_VERSION
hub/app/bin/api
hub/app/bin/worker
hub/app/bin/hub
hub/app/bin/install
hub/app/bin/migrate
hub/app/migrations/*.sql
```

`hub/VERSION` and `hub/app/BUILD_VERSION` are the release version (`1.0.1`). `hub/SCHEMA` stays `1` for this version: the updater does not run SQL, and a higher schema would refuse the swap.

4. Reject the archive if it contains absolute paths, `..`, symlinks, `.env`, a private key, UAT data, logs, or backups.
5. Sign the archive bytes with Ed25519. Record filename, size, SHA-256, signature, and key id. Do not record the private key.

The official file name for this version is `3rdvn-hub-1.0.1.tar.gz`.

## Verify an artifact

In a clean temporary directory:

1. Confirm every tar entry is relative, regular, and stays inside the archive root.
2. Read `hub/VERSION` and require `1.0.1`.
3. Recompute SHA-256 and compare it to the recorded checksum.
4. Verify the Ed25519 signature with the public key for the recorded key id.
5. Confirm the required files above are present.
6. Confirm no secret material is inside.

Do not point this check at a live customer install.

## Approve

Control path: Bản phát hành → create DRAFT on the intended channel → attach the `.tar.gz` once → Candidate → Duyệt.

Attaching the package checks the archive and the version, stores SHA-256, and signs with the control key. The release screen re-reads the stored bytes and shows checksum verified, signature verified, and the public key id. It does not show the private key.

A draft that already has an artifact cannot be edited. A second upload is rejected. Published bytes do not change.

## Publish

**PARTNER publication is MANUAL RELEASE APPROVAL REQUIRED.**

Do not publish PARTNER from a script in this phase. A person publishes from 3RDVN CONTROL only after UAT has passed and the artifact check above has passed. Until that click, status stays `APPROVED` (or earlier). Customer update policy reads only `PUBLISHED` releases, so an approved package is not offered to installations.

INTERNAL, UAT, and DEMO follow the same state machine. Publishing one of those is still a deliberate control action. It is not a partner release.

## Install

Use `backend/cmd/install` against an empty root. Required environment is listed in [INSTALLATION.md](INSTALLATION.md). The installer refuses an existing `VERSION`, pings the database, checks the port, writes `config/api-license` mode `0600`, and registers the instance on channel `PARTNER`.

Then place the verified package payload (`VERSION` and `app/`) into that root. Do not copy `.env` or the signing private key into the root.

Isolated check directory for this phase: `/opt/3rdvn-release-validation`. Do not use `/opt/3rdvn-hub-demo`, do not use production, and do not overwrite `/opt/3rdvn-uat/install`.

## Update

Previous version → this package. The engine in `backend/internal/updater`:

1. Checks SHA-256 and Ed25519 before it writes.
2. Copies `VERSION` and `app/` to `backup/<previous>/`. It does not copy `data/` or `config/`.
3. Swaps in `hub/VERSION` and `hub/app`.
4. Runs `HUB_HEALTH_CMD`, which restarts the install process and requires `GET /healthz` and `GET /essential`.
5. Rolls back `VERSION` and `app/` if health fails.

`current_version` on the instance changes only after a successful apply. PARTNER installations receive that apply through update policy only when the release is `PUBLISHED`. This phase applies the final signed bytes on an isolated previous-version tree and does not publish PARTNER.

## Rollback

If health fails after the swap, the previous `app/` and `VERSION` are restored. `data/` and `config/` stay. Confirm `backup/<previous>/` exists before telling a customer to update. Database downgrade is not offered. See [ROLLBACK.md](ROLLBACK.md).

## Before a partner release

- Tag `v1.0.1` matches the tree that built the package.
- Checksum and signature verify in a clean directory.
- Fresh install passed: installer, database, license, instance, `/healthz`, `/essential`.
- Update from the previous version passed, including restart and health.
- Rollback still restores the previous `app/` and `VERSION` and leaves customer files.
- No private key, `.env`, or customer data in the archive.
- PARTNER status is not `PUBLISHED` until a person approves it.
- Production origin was not changed.

## Explicit non-actions

Do not deploy production. Do not restart production. Do not change Cloudflare. Do not change production nginx. Do not modify the production database. Do not modify legacy Hub or `affhub_demo`. Do not rotate secrets. Do not push Git. Do not publish PARTNER automatically.
