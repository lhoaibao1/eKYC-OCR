import { defineStore } from "pinia"
import { api } from "~/lib/api/client"
import type { Me, Membership, User } from "~/types/api"

export const useSessionStore = defineStore("session", {
  state: () => ({
    user: null as User | null,
    platformRole: "",
    memberships: [] as Membership[],
    idleMinutes: 0,
    uiPref: { ui_system: "", color_mode: "" } as { ui_system: string; color_mode: string },
    loaded: false,
  }),
  actions: {
    async load(force = false) {
      if (this.loaded && !force) return
      try {
        const res = await api<{ data: Me }>("/api/v1/auth/me")
        this.user = res.data.user
        this.platformRole = res.data.platform_role || ""
        this.memberships = res.data.memberships || []
        this.idleMinutes = res.data.session?.idle_minutes || 0
        this.uiPref = res.data.ui_pref ?? { ui_system: "", color_mode: "" }
      } catch {
        this.user = null
        this.platformRole = ""
        this.memberships = []
      } finally {
        this.loaded = true
      }
    },
    reset() {
      this.uiPref = { ui_system: "", color_mode: "" }
      this.user = null
      this.platformRole = ""
      this.memberships = []
      this.loaded = true
    },
  },
})
