import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// A campaign's picture for small tiles (the dashboard's top campaigns and newest orders, owner 2026-10-18: "Logo
// chiến dịch đâu?"): the thumbnail of its first gallery image; "" when it has none (the tile shows initials).
type Camp = { id: string; name?: string; offer?: { thumb_url?: string; banner_url?: string } }
export function useCampaignArt() {
  const q = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: Camp[] }>("/api/v1/campaigns"), staleTime: 30_000 })
  const byId = computed(() => new Map((q.data.value?.data ?? []).map((c) => [String(c.id), c.offer?.thumb_url || c.offer?.banner_url || ""])))
  return (id: unknown) => byId.value.get(String(id ?? "")) ?? ""
}
