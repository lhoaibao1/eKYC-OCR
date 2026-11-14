import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { shortId } from "~/lib/affiliate/present"

type Named = { id: string; name: string; advertiser_id?: string }

export function useNetworkNames() {
  // Each list is asked for only by someone allowed to read it: members opening Tổng quan / Đơn hàng / Tạo link made
  // 3.300 refused calls in 3 days (Prod review, 2026-11-12). Without the list a name falls back to the short id.
  const { can } = useAccess()
  const advertisers = useQuery({
    enabled: () => can("advertisers.read"),
    queryKey: ["/api/v1/advertisers"],
    queryFn: () => api<{ data: Named[] }>("/api/v1/advertisers"),
    staleTime: 30_000,
  })
  const projects = useQuery({
    enabled: () => can("projects.read"),
    queryKey: ["/api/v1/projects"],
    queryFn: () => api<{ data: Named[] }>("/api/v1/projects"),
    staleTime: 30_000,
  })
  const campaigns = useQuery({
    queryKey: ["/api/v1/campaigns"],
    queryFn: () => api<{ data: Named[] }>("/api/v1/campaigns"),
    staleTime: 30_000,
  })
  const publishers = useQuery({
    enabled: () => can("publishers.read"),
    queryKey: ["/api/v1/publishers"],
    queryFn: () => api<{ data: Named[] }>("/api/v1/publishers"),
    staleTime: 30_000,
  })

  function pick(rows: Named[] | undefined, id: unknown) {
    const key = String(id ?? "")
    if (!key) return "—"
    return rows?.find((row) => row.id === key)?.name || shortId(key)
  }

  return {
    advertisers,
    projects,
    campaigns,
    publishers,
    advertiser: (id: unknown) => pick(advertisers.data.value?.data, id),
    project: (id: unknown) => pick(projects.data.value?.data, id),
    campaign: (id: unknown) => pick(campaigns.data.value?.data, id),
    publisher: (id: unknown) => pick(publishers.data.value?.data, id),
    advertiserForProject: (projectId: unknown) => {
      const project = projects.data.value?.data.find((row) => row.id === String(projectId ?? ""))
      if (!project?.advertiser_id) return project ? "—" : shortId(projectId)
      return pick(advertisers.data.value?.data, project.advertiser_id)
    },
  }
}
