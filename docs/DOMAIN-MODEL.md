# Domain model

## Identity

`users` is a global login. `platform_users` is control-plane membership. `tenant_users` is tenant membership. One person can belong to the control plane and to many tenants. A client-supplied tenant id is never accepted unless that user has an active membership.

## Control plane

Tenants, plans, plan modules, quotas, licenses, license module overrides, subscriptions, API licenses, usage counters, domains, branding, platform audit.

## Tenant plane

Members, roles, permissions, overrides. Affiliate entities (advertiser, project, campaign, tracking, click, conversion, postback, commission, ledger, payment) are named packages and screens. Their tables are not migrated in this phase.

## License

Stored status is TRIAL, ACTIVE, SUSPENDED, EXPIRED, or CANCELLED. A past `expires_at` is treated as EXPIRED immediately, even if the row still says ACTIVE. A module is on only when the plan or an override enables it and every dependency is on.

## Money

Not implemented. The later rule is integer đồng, one commission function, and an append-only ledger. Fixed amounts must not be treated as percents.
