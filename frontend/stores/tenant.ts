import { defineStore } from "pinia"
import { api, ApiError, withRetry } from "~/lib/api/client"

// One load at a time (middleware, layout, pages ask together).
let inflight: Promise<void> | null = null

type Context = {
  tenant: { id: string; slug: string; name: string; status: string } | null
  permissions: Record<string, string>
  scope: string
  can_refer?: boolean
  role_name?: string
  role_code?: string
  // Phone header: own RD code, the TeamLead / AM above, how many people below (owner, 2026-10-08).
  me?: { rd_code: string; team_lead_name: string; am_name: string; team_size: number }
  kyc_required?: boolean
  payment_required?: boolean
  consent_required?: boolean // the terms + data consent page comes first (pages/account/consent.vue)
  ekyc_enabled?: boolean
  identity_required?: boolean
  twofa_required?: boolean
  twofa_mode?: string
  modules: Record<string, boolean>
  license: { effective_status?: string; plan_code?: string; expires_at?: string | null } | null
  branding?: { brand_name?: string; primary_color?: string; secondary_color?: string; logo_url?: string } | null
}

export const useTenantStore = defineStore("tenant", {
  state: () => ({
    context: null as Context | null,
    loaded: false,
    error: "",
  }),
  getters: {
    modules: (s) => s.context?.modules ?? {},
  },
  actions: {
    async load(force = false) {
      if (this.loaded && !force && this.context) return
      if (inflight) return inflight
      inflight = (async () => {
        try {
          const res = await withRetry(() => api<{ data: Context }>("/api/v1/tenant/context"))
          this.context = res.data
          this.error = ""
        } catch (err) {
          // A refused answer (signed out, no unit) clears it; a dropped request keeps what we had and is asked again
          // on the next page (owner, 2026-10-30: a lost request here locked Đơn hàng until a full reload).
          if (err instanceof ApiError && err.status > 0 && err.status < 500) this.context = null
          this.error = err instanceof Error ? err.message : "Không tải được ngữ cảnh doanh nghiệp"
        } finally {
          this.loaded = true
          inflight = null
        }
      })()
      return inflight
    },
    reset() {
      this.context = null
      this.loaded = false
      this.error = ""
    },
  },
})
