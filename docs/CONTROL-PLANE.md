# Control plane

Routes under `/control/*` call `/api/v1/control/*`. The platform role comes from the session. The client does not send a tenant id to choose its own authority. Tenant id on create, license, domain, and usage calls is an explicit target chosen by the operator, checked against the tenant row.

| Screen | What it does |
|---|---|
| Dashboard | Platform home. |
| Tenants | Create tenant, initial admin, plan, license, and brand name in one request. Activate or suspend. |
| Plans | Create a plan and attach catalog modules. |
| Modules | Read the catalog. |
| Licenses | Issue a tenant license (plan, status, module overrides). |
| API licenses | Issue, rotate, enable (`active`), disable (`revoked`). Set scopes, modules, rate, daily quota. Secret is returned once and is absent from list payloads. |
| Usage | All-time counts, plan limits, percent of limit when a limit exists, UTC-day windows for API requests, clicks, and conversions. |
| Domains | Record a hostname as `pending`. Operator sets `verified`, `active`, or `disabled`. DNS is not changed. |
| Audit | Actor, action, target, request id, metadata (status before/after on status changes). |
| Billing | Empty. No invoices. See [BILLING-ROADMAP.md](BILLING-ROADMAP.md). |

Operator may read and write domains and API licenses. Support remains read-only. Owner may do all of the above.

Suspending a tenant returns `403` `tenant_suspended` on tenant routes even if the user can still sign in.

Module checks stay on the API. Hiding a nav item is not the security boundary. A disabled module returns a license-blocked response.
