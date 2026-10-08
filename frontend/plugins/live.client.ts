import { queryClient } from "~/lib/query/client"

// Live pages (owner, 2026-10-07: "web realtime, mỗi lần muốn xem dữ liệu là phải load"). The API tells an open page
// which kinds of data changed (GET /api/v1/tenant/live, backend/server/live.go); the lists on screen showing that kind
// reload by themselves. Settings forms are left alone so nothing someone is typing gets overwritten. These reloads
// are not "activity": idle sign-out still happens (plugins/idle.client.ts).
const topics: Record<string, string[]> = {
  orders: ["/api/v1/conversions", "/api/v1/leads", "/api/v1/deeplink-leads", "/api/v1/reports", "/api/v1/dashboard", "/api/v1/projects", "/api/v1/campaigns", "/api/v1/finance", "/api/v1/publishers", "/api/v1/tenant/members", "/api/v1/member"],
  clicks: ["/api/v1/clicks", "/api/v1/reports", "/api/v1/dashboard", "/api/v1/campaigns", "/api/v1/projects", "/api/v1/tracking-links"],
  members: ["/api/v1/publishers", "/api/v1/tenant/members", "/api/v1/tenant/groups", "/api/v1/tenant/kyc", "/api/v1/commission-split"],
  money: ["/api/v1/finance", "/api/v1/payouts", "/api/v1/wallet", "/api/v1/wallet-admin", "/api/v1/dashboard", "/api/v1/reports", "/api/v1/publishers"],
  lost_orders: ["/api/v1/lost-orders"],
  campaigns: ["/api/v1/campaigns", "/api/v1/projects", "/api/v1/catalog", "/api/v1/my-rates", "/api/v1/commission-split"],
  notifications: ["/api/v1/tenant/notifications", "/api/v1/notifications"],
}
// Pages where someone edits a setting: a reload would replace what they are typing.
const editing = /\/(profile|prices|pricing|commission-split|billing|status-map|field-map|config|sync|settings|offer|comments)(\/|$|\?)/

function refresh(changed: string[] | "all") {
  const prefixes = changed === "all" ? Object.values(topics).flat() : changed.flatMap((t) => topics[t] ?? [])
  if (!prefixes.length) return
  void queryClient.invalidateQueries({
    predicate: (q) => {
      const head = q.queryKey[0]
      if (typeof head !== "string" || editing.test(head)) return false
      return prefixes.some((p) => head === p || head.startsWith(`${p}/`) || head.startsWith(`${p}?`))
    },
  })
}

export default defineNuxtPlugin(() => {
  const session = useSessionStore()
  const route = useRoute()
  let source: EventSource | null = null
  let ready = false // a reconnect after a drop reloads everything once: changes may have been missed
  let planned = false // the server ended the stream on purpose (every few minutes): nothing was missed
  let retry: ReturnType<typeof setTimeout> | null = null

  function open() {
    if (source || !session.user || route.path.startsWith("/auth") || route.path.startsWith("/control")) return
    source = new EventSource("/api/v1/tenant/live")
    source.addEventListener("ready", () => {
      if (ready && !planned) refresh("all")
      ready = true
      planned = false
    })
    source.addEventListener("bye", () => { planned = true })
    source.addEventListener("change", (e) => {
      try {
        const data = JSON.parse((e as MessageEvent).data) as { topics?: string[] }
        if (data.topics?.length) refresh(data.topics)
      } catch {
        /* a broken event is skipped */
      }
    })
    source.onerror = () => {
      // Closed for good (signed out, 401): try again later instead of hammering the API.
      if (source?.readyState === EventSource.CLOSED) {
        source = null
        if (retry) clearTimeout(retry)
        retry = setTimeout(() => { retry = null; open() }, 30_000)
      }
    }
  }
  function close() {
    source?.close()
    source = null
  }

  watch(() => session.user, (u) => (u ? open() : close()), { immediate: true })
  watch(() => route.path, () => open())
})
