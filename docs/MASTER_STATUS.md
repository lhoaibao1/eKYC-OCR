# Master status

Updated: 2026-09-27

## Current objective

Make 3RDVN HUB a coherent self-hosted affiliate product on `/opt/3rdvn-affiliate-saas` without breaking the shell that production and UAT are serving.

## Current work area

Documentation of the real product. Runtime shell is restored. Feature work is not in progress in this file's last session.

## Completed work

- UAT and production Nuxt restarted on one build whose HTML chunks exist on disk.
- `HubFrame` again renders `.nova-sidebar` and `.app-topbar`.
- `HubFrame` and `HubCompose` are imported explicitly.
- Chromium on UAT: login, dashboard, campaigns, settings, appearance show sidebar and topbar. Same after switching all five `ui_system` values. Production `/login` shows the login form.
- Commission formula remains `backend/internal/commission`. No production payment was created. Legacy hub was not modified. Partner was not published.

## Failed work

- Alternate `HubFrame` DOM per theme unregistered components and dropped the shell. Reverted to one shell.
- Five full UI systems, light/dark audit, UPL/TKTT import, staff scope, and a fresh lifecycle run are not done.
- `docs/DOMAIN-MODEL.md` still says affiliate tables are not migrated. That sentence is stale. The live schema has those tables. Do not trust that paragraph.

## Next action

Keep the shell mounted. Finish campaign marketplace behavior on the existing campaign list (search, status, project, advertiser, payout sort) using only columns the API already returns. Do not remove sidebar or topbar to do it.

## Known blocker

None external. Remaining product work is implementation.

## Last build

`npm run build` in `frontend/` succeeded after the explicit imports. Entry chunk on that build includes `HubCompose` CSS.

## Last test

No `go test` in the shell-restore session.

## Last browser verification

2026-09-27, headless Chromium: UAT shell on `/app/dashboard`, `/app/campaigns`, `/app/settings`, `/app/appearance`; five theme values still showed `.nova-sidebar` and `.app-topbar`. Production `/login` text is the login form. No campaign row existed, so campaign detail was not opened.

## Last deployment

UAT Nuxt `127.0.0.1:3620` and production Nuxt `127.0.0.1:3420` restarted from that build. API ports unchanged (`3610` / `3410`). Git not committed. HEAD remains `b8a1852` with a dirty tree.
