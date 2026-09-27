import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { shortId } from "~/lib/affiliate/present"

type Named = { id: string; name: string; advertiser_id?: string }

export function useNetworkNames() {
  const advertisers = useQuery({
    queryKey: ["/api/v1/advertisers"],
    queryFn: () => api<{ data: Named[] }>("/api/v1/advertisers"),
    staleTime: 30_000,
  })
  const projects = useQuery({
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
