# Security

Status: the rules below match the code that tests exercise. The 1.0.1 package is signed with the UAT Ed25519 key. The private key is not in Git and not in the package. This is not a production key ceremony and production secrets were not rotated. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

## Trust

Release packages are signed with Ed25519 (`crypto/ed25519`). HMAC is not the release signature.

| Key | Where it lives |
|---|---|
| Private key | 3RDVN Control process only. `SIGNING_KEY_SOURCE` is `env` or `file`. `none` disables signing. |
| Public key | `GET /api/v1/open/release-key` returns `algorithm`, `key_id`, and `public_key`. |
| Test key | The test harness generates a key in memory per run. It is not written to `.env`. |

The private key is not returned by an API, written into a package, logged, put in the installer, or compiled into the Nuxt bundle. `.env.example` names the variables and leaves them empty.

`SIGNING_KEY_SOURCE=file` reads a base64 private key from `SIGNING_PRIVATE_KEY_FILE`. That file must not be in git. There is no cloud KMS adapter.

## Artifact rules

- One artifact per release. A second upload is 409 `artifact already attached`. New bytes need a new version.
- A retired release cannot take an artifact.
- A draft that already has an artifact cannot be edited.
- Filename must be `[A-Za-z0-9._-]+.tar.gz`.
- Extraction rejects absolute paths, `..`, symlinks, non-regular files, more than 200 entries, and files over 32MB.
- `hub/data` and `hub/config` inside a package are ignored.
- Bytes are stored on the local filesystem under `ARTIFACT_DIR`, mode `0600`, keyed by a uuid. PostgreSQL stores metadata only. Responses omit `storage_key`.
- SHA-256 is computed while the file is stored and checked again before download or install.

## Download authorization

`GET /api/v1/open/instance/update-download` authenticates the API license, loads that license's instance, and runs the update policy. Query values for tenant, customer, license, channel, release id, or version cannot widen the decision. A mismatched `release_id` or `version` is 403 `release is not eligible`.

Suspended, revoked, expired, and module-blocked installations do not receive bytes. A tenant session cannot download. A tenant user cannot upload an artifact or read Control history.

There is no permanent public object URL. The bearer token is not placed in the URL.

## Real UAT evidence

Checked on the running UAT API:

- The public key response had algorithm, key id, and public key only.
- The private key was mode `0600` and was absent from the frontend bundle, the API log, the hub log, and the partner install tree.
- The hub log did not contain `sk_`.
- Path traversal, symlink, wrong version, and a bad filename were rejected. The draft stayed without an artifact.
- A PARTNER instance was denied the INTERNAL release. Nothing was published on PARTNER.
- Suspended, revoked, and expired licenses were denied.
- Tampered bytes and a replaced signature were rejected before `VERSION` changed.
- `/api/v1/auth/me` is 401 before login. After login the HUB screens did not repeat it.

Production secrets were not rotated. Cloudflare and `180.93.32.170` were not contacted.


## What is still not a control

This development process can see both Control and the affiliate engine because they share a database. That is not permission for Control to read a customer's clicks or payouts, and the new routes do not query those tables. A production split of the customer database is not done.

## 2026-09-27 shell

UPL, TKTT and lost-order list handlers authorize `leads.read` for the tenant. They do not filter by staff code or ownership. That is a gap, not a frontend filter to add later. Do not log session cookies or signing keys while fixing it.
