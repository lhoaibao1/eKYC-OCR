import { defineStore } from "pinia"
import { api, ApiError, withRetry } from "~/lib/api/client"

// One load at a time: the middleware, the layout and pages all ask at start; they share the same answer.
let inflight: Promise<void> | null = null
import type { Me, Membership, User } from "~/types/api"

export const useSessionStore = defineStore("session", {
  state: () => ({
    user: null as User | null,
    platformRole: "",
    memberships: [] as Membership[],
    idleMinutes: 0,
    uiPref: { ui_system: "", color_mode: "" } as { ui_system: string; color_mode: string },
    loaded: false,
    // The last load could not reach the server (not a "signed out" answer): the app keeps going and asks again.
    unreachable: false,
  }),
  actions: {
    async load(force = false) {
      if (this.loaded && !force && !this.unreachable) return
      if (inflight) return inflight
      inflight = (async () => {
        try {
          const res = await withRetry(() => api<{ data: Me }>("/api/v1/auth/me"))
          this.user = res.data.user
          this.platformRole = res.data.platform_role || ""
          this.memberships = res.data.memberships || []
          this.idleMinutes = res.data.session?.idle_minutes || 0
          this.uiPref = res.data.ui_pref ?? { ui_system: "", color_mode: "" }
          this.unreachable = false
        } catch (err) {
          // Signed out only when the server says so; a dropped request keeps who we knew.
          if (err instanceof ApiError && err.status === 401) {
            this.user = null
            this.platformRole = ""
            this.memberships = []
            this.unreachable = false
          } else {
            this.unreachable = true
          }
        } finally {
          this.loaded = true
          inflight = null
        }
      })()
      return inflight
    },
    reset() {
      this.unreachable = false
      this.uiPref = { ui_system: "", color_mode: "" }
      this.user = null
      this.platformRole = ""
      this.memberships = []
      this.loaded = true
    },
  },
})
