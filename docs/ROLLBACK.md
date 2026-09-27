# Rollback

Status: IMPLEMENTED for the application files of one `HUB_INSTALL_ROOT`. Not a fleet rollback, and not a database downgrade. The 1.0.1 readiness check keeps a previous `backup/` and confirms a failed health gate restores `app/` and `VERSION` without touching `data/` or `config/`. See [RELEASE-RUNBOOK.md](RELEASE-RUNBOOK.md).

## When it runs

`updater.Apply` rolls back only after a backup exists and the swap or the health gate fails.

Health gate: `app/FAIL_HEALTH` present after the swap. The engine then deletes `app/`, copies the backup's `app/` and `VERSION` back, and returns `rolled_back` / `rollback_result=succeeded`. If the restore itself fails, the result is `rollback_failed`. The API does not report success in that case.

The instance `current_version` changes only after `succeeded`. A rollback leaves the previous version in place.

## What is restored

| Restored | Left untouched |
|---|---|
| `VERSION` | `data/` including `data/schema-version` and customer files |
| `app/` | `config/` including `config/api-license` |

The backup directory is `backup/<previous version>/` inside the install root. It is not a portable archive and it is not uploaded to Control.

## Database

If the installed schema version is an integer in `data/schema-version` and the package contains an integer `hub/SCHEMA`:

- lower schema: `schema_downgrade`, no file swap, no backup
- higher schema: `migration_required`, no file swap, no migration
- equal, or either value missing: the file update may proceed

The updater never runs SQL. A release that needs a migration must ship that migration as an explicit, tested step outside this automatic swap. Downgrading a database is not offered.

## Not implemented

Restoring a previous database snapshot, multi-node orchestration, and a partner-machine supervisor. The origin `180.93.32.170` was not rolled back.

## Real UAT

`HUB_HEALTH_CMD` restarts `backend/cmd/hub` and requires HTTP `/healthz`. The bad package `1.0.3` made that endpoint return 503. Files and the Control `current_version` returned to `1.0.1`. The process pid changed. Customer rows and `data/customers.txt` stayed. History recorded `rolled_back`.

If the updater dies after writing `.updating`, the next apply restores the newest `backup/` directory and does not touch `data/` or `config/`. That path is unit-tested. A live `kill -9` of the UAT API in the middle of the copy was not performed.

