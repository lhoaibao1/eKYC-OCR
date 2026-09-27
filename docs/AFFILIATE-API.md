# Affiliate API

Base path `/api/v1`. JSON envelope is `{ "data": ... }` or `{ "error": { "code", "message", "request_id" } }`. Stack traces are not returned.

Session routes use the `saas_session` cookie. Tenant id comes from the single active membership, or from `X-Tenant-ID` when the user belongs to that tenant. A mismatched tenant id is 403.

External routes use `Authorization: Bearer ak_….sk_…`. The license must be active, unexpired, allowed for the client IP, and must include the scope and module. The tenant license must also allow that module. Rate limit and daily quota return 429. This uses the existing API license tables. It does not bypass them.

## Session routes

| Method | Path | Module | Permission |
|---|---|---|---|
| GET, POST | `/advertisers` | advertisers | read / manage |
| GET, PUT | `/advertisers/{id}` | advertisers | read / manage |
| GET, POST | `/projects` | projects | read / manage |
| GET, PUT | `/projects/{id}` | projects | read / manage |
| PUT | `/projects/{id}/integration` | projects | manage |
| GET, POST | `/campaigns` | campaigns | read / manage |
| GET, PUT | `/campaigns/{id}` | campaigns | read / manage |
| POST | `/campaigns/{id}/token` | postback | manage |
| GET, PUT | `/campaigns/{id}/memberships` | campaigns | read / manage |
| GET | `/campaigns/{id}/postbacks` | postback | manage |
| GET, POST | `/publishers` | publishers | read / manage |
| GET, PUT | `/publishers/{id}` | publishers | read / manage |
| GET, POST | `/tracking-links` | tracking | manage |
| PUT | `/tracking-links/{id}` | tracking | manage |
| GET | `/clicks` | clicks | read |
| GET | `/conversions` | conversions | read |
| GET | `/leads` | leads | read |
| GET | `/finance/earnings` | finance | read |
| GET | `/finance/ledger` | finance | read |
| GET | `/finance/balance?publisher_id=` | finance | read |
| POST | `/finance/adjustments` | finance | manage |
| GET, POST | `/payouts` | payments | manage |
| GET | `/reports/summary` | reports | read |

Leads in this phase are the conversion rows. There is no second lead pipeline.

## Public routes

| Method | Path | Auth |
|---|---|---|
| GET | `/track/{code}` | link code plus tenant license |
| GET, POST | `/postbacks/{token}` | campaign token plus tenant license |
| GET | `/open/ping` | API license scope `api.ping`, module `api` |
| GET | `/open/conversions` | API license scope `conversions.read`, module `conversions` |

## Status codes

| Code | When |
|---|---|
| 200 | Read, replay, or idempotent payout |
| 201 | Created |
| 302 | Click redirect |
| 400 | Validation or malformed postback |
| 401 | Missing session, bad token, bad or expired API license |
| 403 | Permission, module, scope, or foreign tenant |
| 404 | Row not in this tenant, or inactive public link |
| 409 | Slug, email, cap, or frozen financial conflict |
| 422 | Illegal transition or payout total mismatch |
| 429 | API rate limit or quota |
| 500 | Unexpected error, message `internal error` |

Campaign create returns `postback_token` once. The hash is what later requests are checked against.

Money fields in postbacks are base-10 integers. `1.5` and scientific notation are rejected.
