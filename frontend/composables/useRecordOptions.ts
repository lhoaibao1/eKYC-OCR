import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

export function useRecordOptions(path: string, enabled: Ref<boolean>, labelKey = "name") {
  const query = useQuery({
    queryKey: [path],
    enabled,
    queryFn: () => api<{ data: Record<string, unknown>[] }>(path),
  })
  const options = computed(() =>
    (query.data.value?.data ?? [])
      .map((row) => ({
        value: String(row.id ?? ""),
        label: String(row[labelKey] ?? row.email ?? row.id ?? ""),
      }))
      .filter((option) => option.value.length > 0),
  )
  return { options, query }
}
