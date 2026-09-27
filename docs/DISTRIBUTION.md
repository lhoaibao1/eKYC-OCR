# Distribution and update control

Status: BINDING product principle. Recorded 2026-09-26. Updated 2026-09-27 for the 1.0.1 release baseline. Instance registry, update policy, artifact storage, Ed25519 signing, authenticated download, the HUB update screen, the file updater, and the installer library are IMPLEMENTED and covered by UAT. They are not deployed to production. PARTNER is not published. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

The customer product is self-hosted affiliate software plus a central 3RDVN license, distribution, and update control plane. It is not central-hosted multi-tenant affiliate software. The API license is the bridge. Customer business data stays on the customer instance.

## What this tree is today

`/opt/3rdvn-affiliate-saas` is one development monolith: Go API, worker, Nuxt, and PostgreSQL `3rdvn_affiliate_saas_dev`. Control-plane screens and the affiliate engine share that process and that database so the engine can be built and reviewed. That co-location is a development convenience. It is not the customer deployment, and it is not a promise that 3RDVN stores publishers, clicks, conversions, commission, ledger, or payouts for customers.

`app.3rdvn.io.vn` currently serves that development tree. Do not treat it as a customer installation. A newer build on that tree is not a partner release. Partner installations receive only a version published on the PARTNER channel. See [RELEASES.md](RELEASES.md).

## Distribution

3RDVN owns the distribution endpoint. A customer receives an installation link or package from 3RDVN. They do not clone a public GitHub repository.

`https://install.3rdvn.io.vn/...` is an example only. Do not hardcode it as the contract. The package may be private, internal, mirrored, artifact-based, or served by a dedicated 3RDVN distribution service.

`git pull`, a public GitHub remote, and hand-copying source are not the product update path.

## API license is the instance control plane

A customer instance talks to the central 3RDVN API license service for activation, identity, license validation, instance registration, domain registration, module entitlement, quota, expiry, renewal, suspension, revocation, version policy, update eligibility, update authorization, release channel, and heartbeat or installation status when required.

Today the API license is still the machine credential: client id, hashed secret, scopes, modules, rate limit, daily quota, expiry, status, and IP allowlist. It does not store a channel or an installed version. Those live on the instance row that the credential registers. `GET /api/v1/open/instance/update-policy` answers which published release that installation may receive. `GET /api/v1/open/instance/update-download` streams that same release after a second policy check, a SHA-256 check, and an Ed25519 check. `POST /api/v1/open/ping` remains a scoped quota call. Instance register, heartbeat, version report, update policy, and download authenticate the same credential and do not consume that quota.

## Update flow

```
customer instance
  → authenticated API license request
3RDVN control API
  → license, instance, version, entitlement, update permission
3RDVN update / distribution service
  → signed release package
customer instance
  → verify package
  → backup
  → update
  → health check
  → rollback if the health check fails
```

The customer UI stays small: current version, available version, release notes, check, update. It lives at Hệ thống → Cập nhật. Allowed states are listed in [UPDATE.md](UPDATE.md). Do not show registry URLs, key paths, package layout, or process supervisor details.

Install stays: API license token, database, port, domain, then register. See [INSTALLATION.md](INSTALLATION.md). After activation the instance may show license, instance, domain, version, modules, and expiry.

## Signing

The central service holds the release-signing private key. `GET /api/v1/open/release-key` publishes the Ed25519 public key and key id. Customer packages are verified with that public key plus the SHA-256 checksum shipped on the download response. The private key is never in the customer package, the installer, the frontend, or the API response. See [SECURITY.md](SECURITY.md).

HMAC is only the API-license secret hash. It is not the release signature.

## Central admin

3RDVN operates customers, licenses, API keys, instances, domains, modules, quotas, versions, releases, update channels, release permissions, activation, suspension, revocation, and audit.

Shipped in this tree, verified by tests and by the 1.0.1 UAT lifecycle: tenants, plans, modules, licenses, API licenses, usage, domains, audit, the release registry, the instance registry, the update-eligibility decision, one signed artifact per release, authenticated download, HUB update execution against `HUB_INSTALL_ROOT`, backup of `VERSION` and `app/`, rollback on failed health, update history, and the installer. PARTNER publication remains a manual approval. Production rollout is not implemented.

Not shipped: a public object URL, delta packages, unattended fleet rollout, automatic database migration, live process restart as a health check, and a production signing ceremony beyond env or file. Do not point the updater at the development checkout.

Relationship:

```
customer (existing tenant row)
  → commercial license
  → API license
  → instance
       → current_version
       → channel
       → domain
       → status
       → update policy
            → newest eligible PUBLISHED release on that channel
            → one signed artifact, downloaded only if that decision still matches
            → update history on the instance
```

The customer is not a new table. An instance is one self-hosted installation, not a hosted copy of that customer's publishers, clicks, or payouts. `instance_id` is a uuid. Domain and IP are not the identity. Control derives the customer, license, channel, and version from the stored rows. A caller-supplied customer id, license id, or channel does not change the decision. The decision is what authorizes the download.

## Data boundary

| Stays on the customer instance | Stays on central 3RDVN |
|---|---|
| Users of that install | License control |
| Publishers, advertisers, campaigns, projects | API license |
| Clicks, conversions, postbacks | Instance identity |
| Commission, ledger, payout, reports | Module entitlement and quota |
| Operational settings | Version, release, update control, lifecycle audit |

## Explicit non-actions

Customer business data stays on the customer instance. This source repository does not contain customer secrets, the signing private key, or a running install.
