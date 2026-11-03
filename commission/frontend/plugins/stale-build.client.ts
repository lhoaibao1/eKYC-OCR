// After a deploy the file names of the app's scripts change. A tab opened before it still has the old ones.
// The page the person is reading stays as it is (owner, 2026-10-07: the page "reloaded by itself" — a background
// prefetch of an old file failed and this plugin reloaded the whole page). Only when they go to another page and
// its file is gone, that page is opened fresh from the server (a normal page load of where they were going).
// One-time links (eKYC ?token=) are never opened again: the token is spent, the server would say "link đã sử dụng".
function reopenable(fullPath: string) {
  const url = new URL(fullPath, window.location.origin)
  for (const k of ["token", "t"]) url.searchParams.delete(k)
  return url.pathname + url.search + url.hash
}

export default defineNuxtPlugin((nuxtApp) => {
  const router = useRouter()
  let stale = false
  let target = ""
  router.beforeEach((to) => {
    // "_v" only made the update load fresh; no page keeps it, whoever copies the query along (owner, 2026-11-01).
    if (to.query._v !== undefined) {
      const { _v, ...query } = to.query
      return { path: to.path, query, hash: to.hash, replace: true }
    }
    target = reopenable(to.fullPath)
    // Known stale: open the next page from the server rather than trying old files.
    if (stale && import.meta.client) {
      window.location.replace(reopenable(to.fullPath))
      return false
    }
  })
  // A background prefetch failed: just remember it.
  window.addEventListener("vite:preloadError", (event) => {
    event.preventDefault()
    stale = true
  })
  // The page they asked for could not load: open it from the server.
  nuxtApp.hook("app:chunkError", () => {
    stale = true
    if (target) window.location.replace(target)
  })

  // Bắt buộc cập nhật (owner, 2026-10-24; before, 2026-10-10, the installed app silently reopened). When the app opens,
  // after signing in, when it comes back after a while and every 3 minutes it asks which build the server runs; on
  // another build UpdateGate covers the app with the new version and a "Cập nhật ngay" button. One-time links
  // (eKYC, contract signing, sign-up) are left alone.
  const exempt = () => /^\/(dk\/|ekyc|econtract)/.test(window.location.pathname)
  const check = () => { if (!exempt()) void checkAppUpdate() }
  // The marker the update added to the address is not kept.
  const here = new URL(window.location.href)
  if (here.searchParams.has("_v")) {
    here.searchParams.delete("_v")
    window.history.replaceState(window.history.state, "", here.pathname + here.search + here.hash)
    // The router read the address before this: it forgets it too (owner, 2026-11-01: "mỗi lần update là phía sau đều
    // có đuôi"); the guard above drops it from every later page change.
    void router.isReady().then(() => {
      if (router.currentRoute.value.query._v !== undefined) void router.replace(router.currentRoute.value.fullPath)
    })
  }
  let hiddenAt = 0
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) hiddenAt = Date.now()
    else if (hiddenAt && Date.now() - hiddenAt > 30_000) check()
  })
  router.afterEach((to, from) => {
    if (from.path.startsWith("/auth/") && !to.path.startsWith("/auth/")) check()
  })
  window.setInterval(check, 3 * 60_000)
  check()
})
