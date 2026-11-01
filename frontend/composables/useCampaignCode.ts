import { useQuery } from "@tanstack/vue-query"
import type { Ref } from "vue"
import { api } from "~/lib/api/client"

// Campaigns and projects open by the campaign's own code (owner, 2026-10-02): /campaigns/TINVAY,
// /partner/projects/TINVAY. A system id in the address still works (old links) and is swapped for the code.
const systemId = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export function isSystemId(v: string) {
  return systemId.test(v)
}

/** The campaign behind a route param that is a code; empty while it loads or when the param is a system id. */
export function useCampaignCode(param: Ref<string>) {
  const byCode = computed(() => Boolean(param.value) && !isSystemId(param.value))
  const query = useQuery({
    queryKey: computed(() => ["/api/v1/campaigns/code", param.value.toUpperCase()]),
    enabled: byCode,
    queryFn: () => api<{ data: { id: string; project_id: string; code: string } }>(`/api/v1/campaigns/code/${encodeURIComponent(param.value)}`),
  })
  return { byCode, query, found: computed(() => (byCode.value ? query.data.value?.data : undefined)) }
}

/** Address of a campaign / project page: its code when it has one. */
export function campaignPath(c: object | undefined) {
  const r = (c ?? {}) as { id?: unknown; slug?: unknown }
  return `/campaigns/${encodeURIComponent(String(r.slug || r.id || ""))}`
}
// A project is its campaign now (owner, 2026-10-27): its address is the campaign's configuration tab.
export function projectPath(projectId: unknown, campaigns: { project_id?: unknown; slug?: unknown }[] | undefined) {
  const own = (campaigns ?? []).filter((c) => c.project_id === projectId)
  return `/campaigns/${encodeURIComponent(String(own.length === 1 && own[0]?.slug ? own[0].slug : projectId))}?tab=settings`
}
