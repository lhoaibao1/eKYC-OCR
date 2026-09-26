import { defineStore } from "pinia"
import { api } from "~/lib/api/client"
import type { Me, Membership, User } from "~/types/api"

export const useSessionStore = defineStore("session", {
  state: () => ({
    user: null as User | null,
    platformRole: "",
    memberships: [] as Membership[],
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
      } catch {
        this.user = null
        this.platformRole = ""
        this.memberships = []
      } finally {
        this.loaded = true
      }
    },
    reset() {
      this.user = null
      this.platformRole = ""
      this.memberships = []
      this.loaded = true
    },
  },
})
