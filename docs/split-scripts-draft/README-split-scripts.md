# Draft split scripts (deploy-uat-v2, promote-uat-v2)

Old scripts are untouched. Drafts only passed `bash -n`; shellcheck is not installed. Nothing was run.

## Assumptions
- Scripts live in `scripts/` of the repo; repo found as `dirname/..`. Tags are looked up in `SRC_REPO` (default = Prod repo path).
- UAT paths copied from deploy-uat: `/opt/3rdvn-uat/{bin/api,web,config,.version,data/uat-release.json,data/uat-notes.json}`, ports 3411/3421, units 3rdvn-uat-api/web.
- Prod paths copied from promote-uat: api `/opt/3rdvn-affiliate-saas/bin/api`, desktop slot `frontend/.output`, mobile `/opt/3rdvn-prod-mobile/web`, ports 3410/3420/3422, `/var/www/hub-nuxt-assets`. Prod runtime is therefore STILL inside the repo; env overrides PROD_REPO/PROD_API/DESKTOP_SLOT/MOBILE_SLOT exist for the move.
- Prod backend reads `config/release.json` relative to its cwd (`app_release.go: releaseFile`). Until that code reads `$RELEASE_STATE_DIR/release.json`, promote mirrors the file back (MIRROR_LEGACY_RELEASE_JSON=1). Set 0 only after the backend change.
- deploy-v2 excludes `release.json` from the `config/` rsync (committed copy is stale) and copies the live one from `$RELEASE_STATE_DIR/release.json` if present.
- `.release.json.hub_version` = the UAT version string printed by uat-release-note.
- Hash of web = sha256 of sorted `sha256sum` lines of every file under web/ (LC_ALL=C). The `tree_sha` function is duplicated in both scripts; keep identical.
- SHA stamp inside the Go binary relies on Go's automatic `vcs.revision`; skipped silently if absent. Nuxt output carries no SHA (hash + `.release.json` only).
- Worktree needs `npm ci` (fresh worktree has no node_modules); lockfile hash stored in `node_modules/.lock-sha`.
- deploy-v2 added a real rollback on failed health (old script had none; it only kept web.old). promote guard: `HUB_BY` must be set.
- promote and deploy share `$BUILD_ROOT/.lock`; scripts/heavy keeps its own lock (distinct, no deadlock).

## Verify on the VPS
- BUILD_ROOT `/opt/3rdvn-build` exists, writable by the user running deploy (and promote's unit), same filesystem owner as the repo (git "dubious ownership" otherwise).
- Does the console set `HUB_BY` (uat.go / release_console.go)? Does it call `promote-uat` by name (needs switching to v2 and passing a tag)? Where does the tag come from?
- `/opt/3rdvn-prod` creatable; `$UAT/data/promote.log` writable.
- `go version -m bin/api` prints `vcs.revision` (needs git in PATH, no `-buildvcs=false`).
- Worktree build works with go module cache / npm cache of the deploy user; first build is cold (time, memory under heavy).
- `scripts/check` gofmt step is effectively a no-op on a clean worktree (uses `git diff HEAD`); vet still runs.
- Does anything else read `$UAT/config/release.json` or the repo's `frontend/.output` (e.g. git-autopush committing release.json)?

## Untested
Everything at runtime: worktree add/refresh, npm ci, rollback paths, hash equality across rsync (file mode/xattr do not matter, content only), flock waits, tag peel for annotated tags, python heredocs.
