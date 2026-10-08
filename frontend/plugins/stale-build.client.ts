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
    target = reopenable(to.fullPath)
    // Known stale: open the next page from the server rather than trying old files.
    if (stale && import.meta.client) {
      window.location.assign(reopenable(to.fullPath))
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
    if (target) window.location.assign(target)
  })
})
