import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { leadFieldColumns, type LeadField } from "~/lib/affiliate/leadFields"

// Report columns for the install's standard lead fields (Settings → Trường báo cáo đơn). A field shows by default
// once some listed order carries it; the rest wait in the column chooser so the table does not open wide and empty.
export function useLeadFieldColumns(path: string) {
  const defs = useQuery({ queryKey: ["/api/v1/tenant/lead-fields"], queryFn: () => api<{ data: { fields: LeadField[] } }>("/api/v1/tenant/lead-fields"), staleTime: 60_000 })
  const list = useQuery({ queryKey: [path], queryFn: () => api<{ data: Record<string, unknown>[] }>(path) })
  return computed(() => {
    const rows = list.data.value?.data ?? []
    const filled = new Set<string>()
    for (const row of rows) for (const [k, v] of Object.entries((row.fields as Record<string, string> | undefined) ?? {})) if (v) filled.add(k)
    const fields = defs.data.value?.data.fields ?? []
    return leadFieldColumns(fields).map((c, i) => (filled.has(fields[i]!.key) ? c : { ...c, meta: { optional: true } }))
  })
}
