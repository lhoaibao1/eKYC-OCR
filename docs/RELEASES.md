# 3RDVN HUB release lifecycle

Status: registry, artifact, signature, and policy-gated download are IMPLEMENTED. UAT has passed for **1.0.1**. Git tag `v1.0.1` is the source that built that package. PARTNER publication is **MANUAL RELEASE APPROVAL REQUIRED**. Nothing here was deployed to production. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

There is one product: **3RDVN HUB** (`3rdvn-hub` on each release row). A channel is a distribution policy for that product. It is not Affiliate SaaS, Affiliate Admin, Customer App, or Partner App.

Code on a branch is not a release. A partner installation is offered a version only when that version is PUBLISHED on PARTNER, the license allows its modules, and the instance is ACTIVE. Any release that is not RETIRED may receive one artifact. A second upload is rejected. A draft that already has an artifact cannot be edited. PUBLISHED bytes do not change. A new tarball is a new version.

## Environments are not channels

| Role | What it is | What it is not |
|---|---|---|
| Development tree | This repository. Where the build is produced. | A partner installation. |
| Official 3RDVN installation | The internal MAIN / UAT / DEMO system 3RDVN operates. | A partner installation. Not `affhub_demo`. |
| Partner installation | A customer-operated 3RDVN HUB. Business data stays there. | The place a new build is tried first. |

`app.3rdvn.io.vn` serves the development tree. Do not describe it as a partner site. A deploy there is not a partner release.

## Lifecycle

```
DEVELOPMENT
  → INTERNAL / UAT        (official 3RDVN installation)
  → RELEASE CANDIDATE
  → VALIDATION
  → APPROVED RELEASE
  → PARTNER RELEASE       (explicit publish on PARTNER)
  → UPDATE POLICY
  → CUSTOMER HUB download, verify, backup, swap, health gate, rollback
```

Real UAT on 2026-09-26 published INTERNAL `1.0.1`, `1.0.2`, `1.0.3`, and `1.0.4` on the UAT database only. `1.0.6` stayed a draft and was used to reject unsafe archives. Nothing was published on PARTNER. This is not a production release and not a partner release.


## Version

No product version field existed before the registry. Go module, npm package, and commercial license rows are not a HUB version.

Scheme: Semantic Versioning 2.0.0. The server rejects build metadata (`1.2.3+git.abc`) and non-SemVer strings. The channel is not part of the version string.

| Form | Example | Use |
|---|---|---|
| Release | `1.3.0` | May be published to PARTNER after approval. |
| Candidate | `1.3.0-rc.1` | Any channel, including a PARTNER draft. Publish on PARTNER is rejected. |
| Build metadata | `1.3.0+git.abc` | Rejected. Not stored. |

## Channels

| Channel | Who it is for |
|---|---|
| INTERNAL | 3RDVN engineering, on the official installation. |
| UAT | Validation before approval. |
| DEMO | Demonstrations of a build 3RDVN selects. |
| PARTNER | The only channel intended for partner installations. |

Example:

| Version | Channel | Partner distribution record? |
|---|---|---|
| `1.3.0-rc.1` | INTERNAL | No |
| `1.3.0-rc.2` | UAT | No |
| `1.3.0` | PARTNER | Only when status is PUBLISHED |

## Release

A release is one version on one channel, stored in `hub_releases`. It holds no publishers, clicks, commissions, or payouts. Artifact, checksum, and signature columns are not in the table.

| Field | Stored |
|---|---|
| product | Always `3rdvn-hub`. |
| version | SemVer, no `+` metadata. |
| channel | INTERNAL, UAT, DEMO, or PARTNER. |
| status | DRAFT, CANDIDATE, APPROVED, PUBLISHED, RETIRED. |
| release_notes, compatibility | Text. Editable only while DRAFT. |
| required_modules | Module keys the commercial license must allow. Empty means no extra module. Editable only while DRAFT. |
| created_by, approved_by, published_by | User ids. Emails are joined for the control UI. |
| created_at, approved_at, published_at, retired_at | Set by the transition that owns them. |

Unique key: product + version + channel. The same version on another channel is a different release.

## States

```
DRAFT → CANDIDATE → APPROVED → PUBLISHED → RETIRED
```

The server rejects every other transition, including RETIRED back to PUBLISHED. There is no REJECTED state.

Enforced now:

- Only a DRAFT can change version, channel, notes, compatibility, or required modules.
- CANDIDATE cannot be published. Only APPROVED can become PUBLISHED.
- PUBLISHED changes only by retiring.
- PARTNER cannot publish a pre-release (`1.3.0-rc.1`). A DRAFT of that pair can exist; publish returns conflict.
- A published or retired PARTNER pre-release is also rejected by a table check.

Not a server rule: the registry does not look for an earlier INTERNAL or UAT row before a PARTNER publish. 3RDVN still validates on the official installation first. That gate is operational until a later phase.

## API

Control plane only. `releases.read` for list and get. `releases.write` for create, draft update, and transitions. Owner may do both. Operator may do both. Support may read. A tenant user is rejected before these actions. Hiding a button is not the check.

| Method | Path |
|---|---|
| GET | `/api/v1/control/releases` |
| POST | `/api/v1/control/releases` |
| GET | `/api/v1/control/releases/{id}` |
| PUT | `/api/v1/control/releases/{id}` |
| POST | `/api/v1/control/releases/{id}/candidate` |
| POST | `/api/v1/control/releases/{id}/approve` |
| POST | `/api/v1/control/releases/{id}/publish` |
| POST | `/api/v1/control/releases/{id}/retire` |

Audit actions, on the existing platform audit log: `release.create`, `release.candidate`, `release.approve`, `release.publish`, `release.retire`. Draft edits are not audited.

The control UI is under 3RDVN CONTROL: Sản phẩm, Phiên bản, Bản phát hành, Kênh, Máy cài. It is not in the 3RDVN HUB sidebar. Sản phẩm and Kênh are fixed lists, not extra tables.

## API license

Today an API license is a credential: `client_id`, `secret_hash`, scopes, modules, rate limit, daily quota, status (`active` or `revoked`), expiry, IP allowlist. It does not store a channel or an installed version. `hub_instances` does, one row per API license. The update policy reads the instance, that credential's license, and PUBLISHED releases. It does not read a package.

Commercial `licenses` (TRIAL, ACTIVE, SUSPENDED, EXPIRED, CANCELLED) and plan modules stay entitlement. They are not software versions and they are not instance statuses (ACTIVE, SUSPENDED, REVOKED). A closed license, or a release whose `required_modules` the license does not allow, is not an available update.

`GET /api/v1/open/instance/update-policy` is the installation's question. `GET /api/v1/control/instances/{id}/update-policy` is the same answer for 3RDVN CONTROL. Neither returns a URL, checksum, or signature.

## What is reused

| Existing | Keep it as | Do not use it for |
|---|---|---|
| `licenses`, `license_modules`, `plans`, `plan_modules` | Commercial entitlement | Version or channel |
| `api_licenses` | Machine credential that owns at most one instance | Installed version or channel |
| `hub_instances` | Installation id, domain, reported version, channel, instance status, last seen | Affiliate business data, or a stored update result |
| `modules` | Product modules inside HUB, and the release module gate | Release channels |
| `platform_audit_logs` | Control-plane audit, including release actions | A second audit log |
| Control UI | Owner system, separate from HUB | A customer menu |

## Later

1. HUB screen "Cập nhật" is implemented. It shows the policy answer only.
2. Signing, package verify, backup, health check, and rollback are implemented. Partner publication stays a manual control action.

The eligibility decision is in place. A customer is offered a package only after PARTNER is published.
