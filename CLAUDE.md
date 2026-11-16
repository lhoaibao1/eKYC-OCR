# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

3RDVN HUB ("3RDHub Vietnam") — a self-hosted affiliate network app (one unit/tenant), live in production on this VPS.
The owner writes in Vietnamese; UI copy is Vietnamese.

**Read the "QUY TẮC BẮT BUỘC" section at the top of `AGENTS.md` first — it is the single place for the owner's
rules (release flow, UAT versions, safety, UI, settled business rules) shared by every AI working here. Add new
rules there, not here.** The rest of `AGENTS.md` is the latest hand-off (state, open work, traps) — read it too. `README.md` is outdated
(there is no `worker/` any more).

## Commands

Everything heavy (builds, tests, typecheck) goes through `scripts/heavy` — the box is shared and small (7.8 GB); it
serialises jobs and caps memory.

```bash
# Backend (Go, module github.com/3rdvn/affiliate-saas)
go vet ./backend/server/ ./backend/cmd/api/
scripts/heavy go build -o bin/api ./backend/cmd/api

# Pre-deploy checks (deploy-uat runs --quick; CI in .github/workflows only vets/builds/typechecks)
scripts/check --quick        # go vet + go.mod tidy
scripts/check --test         # + money/auth tests on the *_test database

# Tests — only against the *_test database (TEST_DATABASE_URL from .env). Never let tests see DATABASE_URL.
set -a; . ./.env; set +a; unset DATABASE_URL
scripts/heavy go test ./backend/server/ -run 'Reconcile|Wallet' -count=1   # targeted (full suite ≈15 min)

# Frontend (Nuxt 4, in frontend/)
cd frontend && ../scripts/heavy npm run build         # HUB_OUTPUT_DIR=… overrides the output dir
cd frontend && ../scripts/heavy npm run typecheck
cd frontend && npm run dev                             # :3412

# sqlc (Postgres queries → sql/generated, package dbgen)
sqlc generate
```

## Environments and release flow (owner rule: UAT first, always)

| | HUB Prod | HUB UAT | Đối soát app Prod | Đối soát app UAT |
|---|---|---|---|---|
| URL | app.3rdvn.io.vn | uat-app.3rdvn.io.vn | doisoat.3rdvn.io.vn | doisoat.3rdvn.io.vn/uat (cookie `hub_env=uat`; `/prod` clears) |
| API | :3410 (`3rdvn-hub-api`) | :3411 | :3450 | :3451 |
| Web | :3420 desktop, :3422 phones/PWA | :3421 | :3460 | :3461 |
| Data | `.env` DATABASE_URL + `data/hub.sqlite` | `/opt/3rdvn-uat` (`hub_uat` + its sqlite) | Prod data | UAT data |

- `scripts/deploy-uat` builds the working tree onto HUB UAT. Prod changes only via the Phát hành console
  (`uat-app.3rdvn.io.vn/phat-hanh`, its own service `3rdvn-release-console` running `/opt/3rdvn-uat/console/api
  release-console` — rebuild that binary when console code changes) → `scripts/promote-uat`. Desktop and PWA are
  promoted separately; release notes are the owner's to approve — propose them, never invent. Do not promote to Prod
  unless the owner presses the button or explicitly says "đẩy prod". `scripts/deploy-web` is emergency-only.
- **Release items (hạng mục):** every new owner-visible feature gets a switch in `config/release-items.json`. Backend
  `s.featureOn` / `s.featureGate` (`backend/server/release_items.go`; UAT and the Đối soát app = all on; Prod = SQLite
  tenant setting `release_items`), public `GET /api/v1/features`, frontend `useFeatures()` / NavItem `feature`. The
  console ticks items per promote (`scripts/release-item on|off KEY`).
- **Đối soát app** is the same codebase built and released apart from HUB: `scripts/deploy-doisoat-uat`,
  `scripts/promote-doisoat` (console card "App Đối soát"). Its API runs with `HUB_ROLE=doisoat`
  (`server.DoisoatApp`: no background jobs). Đối soát changes never go through HUB's deploy/promote. HUB keeps only a
  view-only Đối soát page.
- UAT is a copy of Prod data (`scripts/uat-refresh`, `scripts/uat-from-prod`) with `HUB_ENV=uat` (`server.UATMode`):
  no outbound network, no mail/Zalo/push/partner sync/payouts (so sign-up and password reset are closed there).
- Deploy = build + restart + health check as one unit; never leave a service half-deployed.

## Architecture

**Backend** — `backend/cmd/api/main.go` boots everything (also CLI subcommands: `release-console`, `member-create`,
…) and, on Prod only, starts the background loops (partner sync, postbacks, Zalo bot/OA, payouts, live updates,
backups). Almost all logic lives in one large package, `backend/server/` (~250 files, one feature per file);
`server.go` `Handler()` holds the whole chi route table (public `/api/v1/...`, `/api/v1/tenant/...` behind auth,
partner API). `backend/internal/*` holds smaller domain packages (rbac, conversion status, commission, signing…),
`backend/internal/platform/*` config/db/http helpers (`platformhttp.WriteData/WriteError`, context user/tenant ids).

- **Two stores by design:** Postgres (pgx + sqlc) holds money and events — campaigns, conversions (orders), clicks,
  earnings, payouts, withdrawals, wallet credits, partner payments, finance tables. SQLite (`backend/server/lite.go`,
  `s.lite`) holds roles/permissions, settings (`tenant_setting` key/value JSON, often tenant `uuid.Nil`), member
  hierarchy, campaign content, tracking links.
- **Schema changes:** add `migrations/00NN_*.sql` *and* an idempotent `ensure…` at startup / first use (pattern:
  `ensureFinance`, `ensureSplitEarnings`) — Prod is not migrated by a separate step.
- **Access:** `s.allow(w, r, module, permission)` / `s.can(r, perm)`; data scope via `s.dataScope(r)` (`All` = whole
  unit; otherwise publishers in the person's line). Roles are fixed (8, line HOD → AM → TeamLead → members); members
  see only their own money.
- **Per-project partner mapping** lives in `config/projects/<CODE>.json` (campaign code = slug, used in URLs).
- **Files live on RustFS only** (since 2026-11-14, `secrets/files-mode` = `only`): always go through `filestore.go`
  `putFile`/`getFile`/`deleteFile`/`listArea`/`fileStamp` with a file area — never read `data/<area>/` from disk
  (it holds only the eKYC key `data/kyc/key`). Private areas are sealed. Backups pack files from RustFS;
  `bin/api files-export DIR` copies them out (used by `scripts/uat-refresh`; UAT itself has no RustFS and stays on disk).
- **Legal texts + consent:** `legal_texts.go` must describe what the app really does (data collected, recipients,
  retention). `consent.go` records consent per purpose (Nghị định 356); bumping `legalUpdated` re-asks everyone.
  Route gate order in `middleware/tenant.ts`: consent → eKYC → identity → payment → 2FA.
- Comments name the owner's request and date ("owner, 2026-10-30: …") — keep that style; it records why.

**Frontend** — `frontend/`, Nuxt 4 SPA (`ssr: false`), Vue + Pinia + TanStack Query, Tailwind plus theme CSS in
`public/astra`, `public/themes`. Page files stay put; their URLs are remapped by `lib/routeMoves.ts` (menu folders:
`/report`, `/partner`, `/payment`, `/user_manager`, `/setting`). Menu = `lib/navigation.ts` + saved layout
(`composables/useNavLayout.ts`); visibility = `composables/useAccess.ts`; route gate = `middleware/tenant.ts`.
Phones get their own "VIP Aurora" UI (`usePhone()`) and a separate build (:3422); there is no install gate any more. Host middlewares
(`*-host.global.ts`) turn the same app into the ekyc / econtract / doisoat sites. Nitro plugins in `server/` inject
per-path share meta and brand tags.

- Anything called from route middleware (`useAccess`, `useFeatures`, stores) must not use setup-only composables
  (vue-query) and must not treat a dropped request as "signed out" or "no rights" — stores dedupe and `withRetry`.
- No loading effects (spinners, "Đang tải…", top bars); in-app confirms only (`askConfirm` / `askText`, never
  `window.confirm`); every growing list is paged (`usePager` + `ListPager`).

## Verifying UI

No admin password is available; screenshot pages with the CDP harness against a built web server and mocked
`/api/v1` responses (headless shell at `/tmp/3rdvn-browser/browsers/chromium_headless_shell-*`, playwright-core in
`/tmp/3rdvn-browser/node_modules`). Clear the browser profile between builds — the service worker caches old bundles.
Trap: the UAT web on `127.0.0.1:3421` proxies `/api` to the **Prod** API (Nitro route rule); check UAT data through
`https://uat-app.3rdvn.io.vn` or mock every `/api` call.
