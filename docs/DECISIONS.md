# Decisions

## 2026-09-26 — Shared platform package is module-root internal

`worker/` cannot import `backend/internal` under Go's visibility rule. The API and the worker both need config, database, logging, and HTTP helpers. Those packages live in `internal/platform`. `backend/internal/platform` only records why. This is a compiler constraint, not a second platform.

## 2026-09-26 — sqlc is the repository

Handlers do not contain SQL. `sql/queries` is the query source. Generated code is committed so a build does not require sqlc. A small migrator applies `migrations/*.sql` and records `schema_migrations`. Goose was not used because an up/down file in one migration confuses sqlc's schema loader.

## 2026-09-26 — One global user, two memberships

`platform_users` and `tenant_users` reference `users`. Separate password tables would let one email diverge. Platform role is an enum, not a tenant permission, so a tenant admin cannot grant control-plane power.

## 2026-09-26 — Redis and Asynq wait

Sessions and usage counters are in PostgreSQL so a cache miss cannot change authorization or money. There is no job yet that needs a queue. The worker runs, lists zero jobs, and is not started by the API.

## 2026-09-26 — License expiry is evaluated on read

A worker that flips EXPIRED later would leave a window where an expired tenant still calls the API. The read path treats a past timestamp as expired.

## 2026-09-26 — Affiliate schema is not migrated yet

Creating conversion and ledger tables before the commission function exists would freeze the wrong money model. The legacy double calculator is the reason. Tables arrive with the engine and its tests.

## 2026-09-26 — Frontend source root stays at frontend/

Nuxt 4 would otherwise treat `app/` as the source directory and move `pages/`. `ssr: false` keeps the session cookie on the Nuxt host through the `/api` proxy.

## 2026-09-26 — Bind localhost only

The API listens on `127.0.0.1:3410`, the worker on `127.0.0.1:3411`, Nuxt on `127.0.0.1:3412`. Nginx, DNS, and the legacy PM2 processes are not changed.

## 2026-09-26 — Go 1.26

`golang.org/x/crypto` v0.57 requires Go 1.26. The module records that. The VPS image originally had Go 1.25.1; the toolchain download supplies 1.26 for this module only.
