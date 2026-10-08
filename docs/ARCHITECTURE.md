# Architecture

One modular monolith. Go API and Go worker are separate processes. Nuxt is the only frontend. PostgreSQL is the system of record. Redis is not connected.

Request path: HTTP handler in `backend/server` → domain rules in `backend/internal` → sqlc or explicit SQL → PostgreSQL.

The API does not run background timers. The worker owns the scheduler.

Planes:

- Tenant UI uses layout `tenant` and `AppShell` → `HubFrame`. `HubFrame` must always render `.nova-sidebar` and `.app-topbar`. Page bodies may use `HubCompose` for theme composition. Named slots must not be the only content if a component fails to resolve.
- Control UI uses the control branch of `AppShell`. It is not the customer HUB.

Shell rule after the 2026-09-27 regression: a theme may change composition inside the shell. It must not replace the shell with an unregistered component, and it must not remove the sidebar or topbar. `HubFrame` and `HubCompose` are imported explicitly because directory auto-import did not register those names, which rendered empty `<hubframe>` tags.

Money formula lives only in `backend/internal/commission`. Do not add a second calculator.

Appearance is `install_appearance` plus `GET/PUT /api/v1/tenant/appearance` and public `GET /api/v1/appearance`. It is configuration, not a second application.
