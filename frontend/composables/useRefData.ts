import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Reference lists served by the API (embedded there, so they work offline from third parties).
export type RefBank = { code: string; bin: string; short_name: string; name: string; logo: string }
export type RefPlace = { code: number; name: string }

const day = 24 * 60 * 60 * 1000

export function useBanks() {
  return useQuery({ queryKey: ["/api/v1/ref/banks"], queryFn: () => api<{ data: RefBank[] }>("/api/v1/ref/banks"), staleTime: day })
}
export function useProvinces() {
  return useQuery({ queryKey: ["/api/v1/ref/provinces"], queryFn: () => api<{ data: RefPlace[] }>("/api/v1/ref/provinces"), staleTime: day })
}
export function useWards(province: MaybeRefOrGetter<number | null>) {
  return useQuery({
    queryKey: computed(() => ["/api/v1/ref/wards", toValue(province)]),
    queryFn: () => api<{ data: RefPlace[] }>(`/api/v1/ref/provinces/${toValue(province)}/wards`),
    enabled: computed(() => Boolean(toValue(province))),
    staleTime: day,
  })
}
export function useIDIssuers() {
  return useQuery({ queryKey: ["/api/v1/ref/id-issuers"], queryFn: () => api<{ data: string[] }>("/api/v1/ref/id-issuers"), staleTime: day })
}
