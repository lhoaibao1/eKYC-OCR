import { defineStore } from "pinia"
import { api } from "~/lib/api/client"

type Context = {
  tenant: { id: string; slug: string; name: string; status: string } | null
  permissions: Record<string, string>
  scope: string
  can_refer?: boolean
  role_name?: string
  kyc_required?: boolean
  payment_required?: boolean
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
      if (this.loaded && !force) return
      try {
        const res = await api<{ data: Context }>("/api/v1/tenant/context")
        this.context = res.data
        this.error = ""
      } catch (err) {
        this.context = null
        this.error = err instanceof Error ? err.message : "Không tải được ngữ cảnh doanh nghiệp"
      } finally {
        this.loaded = true
      }
    },
    reset() {
      this.context = null
      this.loaded = false
      this.error = ""
    },
  },
})
