import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// The addresses links are built with (Settings → Tên miền); the app's own address until a domain is set.
export type DomainBases = { app: string; link: string; postback: string; endpoint: string }
export const domainConfigKey = ["/api/v1/tenant/domain-config"]

export function useDomainBases() {
  const q = useQuery({ queryKey: domainConfigKey, queryFn: () => api<{ data: { bases: DomainBases } }>("/api/v1/tenant/domain-config"), staleTime: 60_000 })
  const origin = typeof window === "undefined" ? "" : window.location.origin
  return computed<DomainBases>(() => q.data.value?.data.bases ?? { app: origin, link: origin, postback: origin, endpoint: origin })
}
