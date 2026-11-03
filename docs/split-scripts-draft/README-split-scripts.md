# Draft split scripts (deploy-uat-v2, promote-uat-v2)

Old scripts are untouched. Drafts only passed `bash -n`; shellcheck is not installed. Nothing was run.

## Assumptions
- Scripts live in `scripts/` of the repo; repo found as `dirname/..`. Tags are looked up in `SRC_REPO` (default = Prod repo path).
- UAT paths copied from deploy-uat: `/opt/3rdvn-uat/{bin/api,web,config,.version,data/uat-release.json,data/uat-notes.json}`, ports 3411/3421, units 3rdvn-uat-api/web.
- Prod paths copied from promote-uat: api `/opt/3rdvn-affiliate-saas/bin/api`, desktop slot `frontend/.output`, mobile `/opt/3rdvn-prod-mobile/web`, ports 3410/3420/3422, `/var/www/hub-nuxt-assets`. Prod runtime is therefore STILL inside the repo; env overrides PROD_REPO/PROD_API/DESKTOP_SLOT/MOBILE_SLOT exist for the move.
- Prod backend reads `config/release.json` relative to its cwd (`app_release.go: releaseFile`). Until that code reads `$RELEASE_STATE_DIR/release.json`, promote mirrors the file back (MIRROR_LEGACY_RELEASE_JSON=1). Set 0 only after the backend change.
- deploy-v2 rsyncs the LIVE tree's `$SRC/config/` (like the old script; release-items.json etc. are mutated live), excluding `release.json`, which comes from `$RELEASE_STATE_DIR` (default `$SRC/config` until the move). No release.json anywhere = hard failure (no 2.0.0 fallback).
- `.release.json.hub_version` = the UAT version string printed by uat-release-note.
- Hash of web = sha256 of sorted `sha256sum` lines of every file under web/ (LC_ALL=C). The `tree_sha` function is duplicated in both scripts; keep identical.
- SHA stamp inside the Go binary relies on Go's `vcs.revision`/`vcs.modified=false`; empty or mismatching = hard failure. Nuxt output carries no SHA (hash + `.release.json` only).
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

## deploy-uat-v2 review round (what changed)
- vcs.revision parsed correctly (`build<TAB>vcs.revision=`), vcs.modified must be false, empty = fail.
- `GIT_CONFIG_*` safe.directory=* exported; clear error if git cannot read the repo.
- Prod version read from `$RELEASE_STATE_DIR/release.json` (default `$SRC/config`), fallback `$SRC/config`, else fail.
- Rollback now runs from an EXIT trap for any failure between swap and the final stamp (set +e inside): restores web, api, config (config.old), uat-notes.json, uat-release.json, .version and the previous `.release.json`. `.release.json` is moved aside before the swap, so an unstamped UAT is refused by promote.
- Tooling from `$SRC/scripts/{heavy,uat-release-note}`. `scripts/check` does `cd "$(dirname "$0")/.."`, so it would check the live tree; vet and `go mod tidy -diff` run directly in the worktree instead (gofmt skipped: no-op on a clean tree; typecheck is not part of --quick).
- Worktree: prune, same-repo check via git-common-dir, refuse a plain leftover dir (never deleted), `add --detach --force`, `git clean -fdXq -e '!node_modules'` guarded by toplevel check.
- web swap conditional; web.new/api.new removed on any exit; web/api hashes computed before restart; /app-version parsed with a clear failure.
- Not done: the old `scripts/deploy-uat` was NOT edited and has no lock. It must never run concurrently with deploy-uat-v2 (or promote-v2); the flock only protects v2 scripts.
- Not done: rollback does not undo DB migrations the new API may have run at startup.

## Run on the VPS, 2026-11-03 (deploy-uat-v2 only; promote-uat-v2 still never run)
- Run 1 stopped before the swap: Go does NOT stamp `vcs.revision` in a `git worktree` (`.git` is a file there), silently.
  Fixed: the build checkout is now `git clone --shared --no-checkout $SRC $BUILD_ROOT/uat-src` (real `.git` dir, ~300 KB).
- Run 2 deployed commit c232cbe → UAT **2.1.14-uat.2**; `.release.json` written; web tree hash and api sha256 recomputed
  equal (nothing writes into web/ at runtime); `go version -m` shows the commit, `vcs.modified=false`.
- Run 3 (same commit) stopped before the swap: `git clean -fdX -e '!node_modules'` walks into node_modules and deletes
  every package's `bin/` and `dist/` (repo ignore rules). Fixed: node_modules is renamed aside during the clean; npm ci
  also runs when `node_modules/.bin/nuxt` is missing, not only on a lockfile change.
- Run 4: rollback test — a curl shim on PATH answered 503 to the first 40 `/healthz` probes. The script swapped, saw the
  failure, rolled back; afterwards web hash, api sha, `.release.json`, `uat-release.json`, `.version` were byte-identical
  to before and no `*.new`/`*.old`/`.prev` leftovers remained.
- Found on the way: `frontend/components/data/` (DataTable, ColumnChooser, FilterBar) was never in git (root `data/`
  ignore rule) — tracked in c232cbe; any build from a commit before that is broken.
- Not yet seen: a run that reuses an intact node_modules (next normal run will show it).

## Still untested / verify on the VPS
Everything (never executed, only `bash -n`). Check: `git rev-parse --path-format=absolute` (git >= 2.31); `git clean -e '!node_modules'` really keeps frontend/node_modules; `go version -m` output format on this Go; `$STASH` under BUILD_ROOT writable; `go mod tidy -diff` available; rollback by forcing a failed health (e.g. on a copy); that nothing else uses `.release.json.prev` / `config.old` names.

---

## promote-uat-v2 changes (review round 1)

**Status: promote-uat-v2 must NOT be wired (no console/systemd call, no rename over `scripts/promote-uat`) until the Go change below exists.** Not run, only `bash -n`; `tree_sha` smoke-tested in isolation.

### Go change needed (future, `backend/server/release_console.go`)
- `consoleStart(job, script, by string)` (l.~74-76) passes no script arguments and only `--setenv=HUB_BY`. Add a variadic/extra param, e.g. `consoleStart(job, script, by string, args ...string)`, that appends `args` after the script path and, for the promote job only, `--setenv=CONFIRM_PROD=<tag>`: `exec.Command("systemd-run", ..., "--setenv=HUB_BY="+by, "--setenv=CONFIRM_PROD="+tag, uatRepo+"/scripts/"+script, tag)`.
- The promote handler (l.~196, `consoleStart("promote", "promote-uat", who)`) must call `consoleStart("promote", "promote-uat-v2", who, tag)` with the same `tag` for both the argument and `CONFIRM_PROD`. Source of the tag: the release tag that deploy-uat-v2 created/recorded for the UAT build (read it from `$UAT/.release.json`, or take it from the request and verify it equals that file's tag). The handler should also reject an empty/unknown tag before writing `promote-notes.json`.
- Until then the old `promote-uat` stays in use and v2 is only reachable by a manual run: `HUB_BY=owner CONFIRM_PROD=<tag> scripts/promote-uat-v2 <tag>`.

### What changed in the script
1. Log redirect now precedes usage/HUB_BY/CONFIRM checks (errors go to promote.log, not stderr). Gate refusals after the lock (tag missing, sha/hash mismatch, no .release.json) delete `promote-notes.json`; usage/auth/lock refusals do not (they could belong to a concurrent real promote).
2. `CONFIRM_PROD` must equal the tag; `HUB_BY` still required.
3. `rollback()` does `set +e`, runs every restore/restart step, reports each failure.
4. `trap on_exit EXIT` (plus INT/TERM/HUP mapped to exit) rolls back on any non-zero exit when `ARMED=1` and `DONE!=1`; single path (no explicit rollback calls, trap cleared on entry). `$BACK` verified (api non-empty and identical to Prod, web dirs non-empty) before `ARMED=1`.
5. After health: `set +e`; each failure logs `Prod OK, state not recorded: <step>`; notes kept if any step failed; exit 3 at the end.
6. Legacy mirror written to `release.json.tmp` then `mv`; backend still reads `$REPO/config/release.json`.
7. `tree_sha` now: NUL-separated, `xargs -r`, `sha256sum -z`, plus symlink records (`L <target>  <path>`). **This changes the hash format: deploy-uat-v2 must use the identical function or the gate will always refuse.**
8. Lock: `flock -w 60`; `9>&-` on `systemctl` and `release-item`. rsync/cp/python still inherit fd 9 but are short-lived and not daemonising.
