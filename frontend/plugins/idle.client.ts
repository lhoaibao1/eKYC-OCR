import { api } from "~/lib/api/client"
import { queryClient } from "~/lib/query/client"

// Idle sign-out. The server is the authority (it refuses a session that has been idle too long); this plugin
// makes the browser (1) tell the server once a minute that a person is really using the page — mouse, keys,
// touch, scroll — and (2) sign out right at the limit instead of waiting for the next click to fail.
// Background polling never counts as activity, so a forgotten tab does not keep a session alive.
export default defineNuxtPlugin(() => {
  const session = useSessionStore()
  let last = Date.now() // last real input
  let told = 0 // last time the server was told
  const mark = () => { last = Date.now() }
  for (const ev of ["pointerdown", "keydown", "touchstart", "wheel", "scroll"]) window.addEventListener(ev, mark, { passive: true, capture: true })

  async function leave() {
    try { await api("/api/v1/auth/logout", { method: "POST", body: {} }) } catch { /* the session is over either way */ }
    session.reset()
    useTenantStore().reset()
    queryClient.clear()
    window.location.assign("/auth/login?reason=idle")
  }

  setInterval(() => {
    if (!session.user || !session.idleMinutes) return
    const limit = session.idleMinutes * 60_000
    if (Date.now() - last >= limit) return void leave()
    // Active since the last ping: tell the server (the request itself carries the flag).
    if (last > told && document.visibilityState === "visible") {
      told = Date.now()
      api("/api/v1/session/touch", { method: "POST", body: {}, headers: { "X-Activity": "1" } }).catch(() => {})
    }
  }, 30_000)

  // Coming back to a tab that slept: check at once.
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "visible" && session.user && session.idleMinutes && Date.now() - last >= session.idleMinutes * 60_000) void leave()
  })
})
