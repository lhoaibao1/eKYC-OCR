import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Only members the admin asked to sign have a contract (owner, 2026-10-11); its links show only for them.
export function useContractOn() {
  const q = useQuery({ queryKey: ["/api/v1/tenant/contract", false], queryFn: () => api<{ data: { status: string } }>("/api/v1/tenant/contract"), retry: false, staleTime: 60_000 })
  const status = computed(() => q.data.value?.data.status ?? "none")
  return { on: computed(() => status.value !== "none"), signed: computed(() => status.value === "signed" || status.value === "approved"), status, query: q }
}
