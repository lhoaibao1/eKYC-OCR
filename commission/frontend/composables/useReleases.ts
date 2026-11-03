import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// Phiên bản (owner, 2026-10-25: "chia ra pwa & mini app riêng desktop riêng"): the owner names and describes each
// release when they promote UAT to Prod — one list for computers ("desktop"), one for phones ("mobile": the web app
// on a phone and the Zalo Mini App). GET /api/v1/app/release, read at run time so a note never needs a new build.
export type Release = { version: string; date: string; notes: string[]; history?: Release[] }
export type Channel = "desktop" | "mobile"

export function useReleases() {
  const q = useQuery({
    queryKey: ["/api/v1/app/release"],
    queryFn: () => api<{ data: Partial<Record<Channel, Release>> }>("/api/v1/app/release"),
    staleTime: 60_000,
  })
  const phone = usePhone()
  const channel = computed<Channel>(() => (phone.value ? "mobile" : "desktop"))
  const of = (c: Channel) => q.data.value?.data[c] ?? null
  return { query: q, channel, of, mine: computed(() => of(channel.value)) }
}

export const channelLabel: Record<Channel, string> = { desktop: "Máy tính", mobile: "Điện thoại (PWA & Mini App)" }
