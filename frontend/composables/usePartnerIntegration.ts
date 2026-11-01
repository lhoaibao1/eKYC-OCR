import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Tích hợp API (2026-10-19): a Partner works on its own keys and postbacks; an admin picks a Partner (?partner=) and
// creates keys and postbacks for it. Every integration page reads the same overview — the API base URL (the unit's
// Postback domain), the Partner's Pub ID and API key, the macros, the campaigns a postback can be for.
export type HookCampaign = { id: string; code: string; name: string; status: string }
export type PartnerOverview = {
  base_url: string; link_base?: string; pub_id: string; api_key: string; key_created_at?: number; key_last_used_at?: number
  macros: string[]; campaigns: HookCampaign[]
}
export type PartnerAccount = {
  id: string; name: string; email: string; phone: string; code: string; contact: string; note: string; status: "active" | "disabled"
  keys: number; connected: boolean; postbacks: number; last_used_at: number; sent_24h: number; failed_24h: number
}

/** Who the integration pages work on: the signed-in Partner, or the Partner an admin picked. */
export function usePartnerTarget() {
  const route = useRoute()
  const tenant = useTenantStore()
  const asAdmin = computed(() => tenant.context?.role_code !== "partner")
  const partner = computed(() => (asAdmin.value && typeof route.query.partner === "string" ? route.query.partner : ""))
  const ready = computed(() => !asAdmin.value || Boolean(partner.value))
  /** An API path for the chosen Partner. */
  const path = (p: string) => (asAdmin.value && partner.value ? `${p}${p.includes("?") ? "&" : "?"}partner=${partner.value}` : p)
  /** An in-app link that keeps the chosen Partner. */
  const link = (to: string) => (asAdmin.value && partner.value ? { path: to, query: { partner: partner.value } } : to)
  const partners = useQuery({
    queryKey: ["/api/v1/integration/partners"],
    queryFn: () => api<{ data: PartnerAccount[] }>("/api/v1/integration/partners"),
    enabled: asAdmin,
  })
  const current = computed(() => partners.data.value?.data.find((p) => p.id === partner.value))
  return { asAdmin, partner, ready, path, link, partners, current }
}

export function usePartnerIntegration() {
  const t = usePartnerTarget()
  return useQuery({
    queryKey: computed(() => ["/api/v1/integration", t.partner.value]),
    queryFn: () => api<{ data: PartnerOverview }>(t.path("/api/v1/integration")),
  })
}

export const unixStamp = (n: number) => (n ? new Date(n * 1000).toLocaleString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh", hour: "2-digit", minute: "2-digit", day: "2-digit", month: "2-digit", year: "numeric" }) : "")
