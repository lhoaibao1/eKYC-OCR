# Architecture

Status: foundation IMPLEMENTED and TESTED on the development database. Not VERIFIED in a browser against a running Nuxt server until the frontend build is checked in the same change.

This is one modular monolith. The Go API and the Go worker are separate processes in one module. Nuxt is the only frontend. PostgreSQL is the system of record. Redis is not connected.

Request path:

HTTP handler in `backend/server` → pure domain rules in `backend/internal/{rbac,licensing,auth,api_license,usage}` → sqlc queries in `sql/generated` → PostgreSQL.

The API process does not run background timers. The worker process owns the scheduler, which currently has no business jobs.

See DECISIONS.md for deviations from the requested directory layout.
