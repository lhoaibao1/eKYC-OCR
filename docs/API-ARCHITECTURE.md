# API architecture

Base path `/api/v1`. Success body is `{ "data": ... }`. Error body is `{ "error": { "code", "message", "request_id" } }`.

| Code | Meaning |
|---|---|
| 400 validation | Bad input, including `tenant_required` |
| 401 unauthorized | Missing session or bad API credential |
| 403 forbidden | Membership, permission, or IP allowlist |
| 403 license_blocked | Module not licensed or license expired |
| 404 not_found | Missing member or API license |
| 409 conflict | Duplicate slug, plan, role, or membership |
| 422 last_admin | Removing the last protected tenant admin |
| 429 rate_limited / quota_exceeded | API license or plan cap |
| 500 internal | Unexpected failure, no internal detail |

Session cookie `saas_session` is HttpOnly. Platform routes require a `platform_users` row. Tenant routes require membership. `X-Tenant-ID` selects among memberships and is ignored if the user is not a member.

`GET /healthz` and `GET /readyz` are outside `/api/v1`. Readiness pings PostgreSQL.

`GET /api/v1/open/ping` is the API-license probe: bearer `ak_….sk_…`, scope `api.ping`, module `api`, tenant license, rate limit, then quotas.
