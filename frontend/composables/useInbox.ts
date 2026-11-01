import { useQuery, useQueryClient } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"

// The person's own notifications (owner, 2026-10-08: the bell "cho có"). The unread number shows on the bells and
// on the app icon; live updates (plugins/live.client.ts, topic "notifications") refresh it at once, and it is
// re-asked every minute and whenever the app comes back to the front.
export type InboxItem = { id: string; title: string; body: string; link: string; kind: string; created_at: string; read_at: string | null }

export const inboxKey = ["/api/v1/tenant/notifications"]

// Loại thông báo (owner, 2026-10-24/26): Đơn hàng, Thư (hợp đồng, định danh, chiến dịch, bình luận), Ví, Hệ thống —
// the tabs of the Thông báo page and of the desktop bell.
export type InboxCategory = "order" | "mail" | "wallet" | "system"
export function inboxCategory(kind: string): InboxCategory {
  if (kind.startsWith("order_") || kind === "mgr_order_new" || kind === "mgr_lost_order") return "order"
  if (kind === "wallet_credited" || kind === "payout_created" || kind.startsWith("withdraw_") || kind.startsWith("mgr_withdraw_")) return "wallet"
  if (/^(contract_|join_|kyc_)/.test(kind) || kind === "comment_reply") return "mail"
  return "system"
}
export const inboxCategories: [InboxCategory | "", string][] = [["", "Tất cả"], ["order", "Đơn hàng"], ["mail", "Thư"], ["wallet", "Ví"], ["system", "Hệ thống"]]
export const unreadKey = ["/api/v1/tenant/notifications/unread"]

export function useUnread() {
  const q = useQuery({
    queryKey: unreadKey,
    queryFn: () => api<{ data: { count: number } }>("/api/v1/tenant/notifications/unread"),
    refetchInterval: 60_000,
    refetchOnWindowFocus: true,
  })
  const count = computed(() => q.data.value?.data.count ?? 0)
  if (import.meta.client) {
    watch(count, (n) => {
      const nav = navigator as Navigator & { setAppBadge?: (n?: number) => Promise<void>; clearAppBadge?: () => Promise<void> }
      try {
        if (n > 0) nav.setAppBadge?.(n)?.catch(() => {})
        else nav.clearAppBadge?.()?.catch(() => {})
      } catch {}
    }, { immediate: true })
  }
  return count
}

export function useInboxActions() {
  const client = useQueryClient()
  async function open(item: InboxItem) {
    if (!item.read_at) {
      client.setQueryData<{ data: InboxItem[] }>(inboxKey, (old) => old && { data: old.data.map((x) => (x.id === item.id ? { ...x, read_at: new Date().toISOString() } : x)) })
      client.setQueryData<{ data: { count: number } }>(unreadKey, (old) => old && { data: { count: Math.max(0, old.data.count - 1) } })
      api(`/api/v1/tenant/notifications/${item.id}/read`, { method: "POST" }).catch(() => {})
    }
    if (item.link) await navigateTo(item.link)
  }
  async function readAll() {
    await api("/api/v1/tenant/notifications/read-all", { method: "POST" })
    await Promise.all([client.invalidateQueries({ queryKey: inboxKey }), client.invalidateQueries({ queryKey: unreadKey })])
  }
  return { open, readAll }
}

// ---- phone notifications (Web Push) ----

function keyBytes(b64: string) {
  const pad = "=".repeat((4 - (b64.length % 4)) % 4)
  const raw = atob((b64 + pad).replace(/-/g, "+").replace(/_/g, "/"))
  return Uint8Array.from(raw, (c) => c.charCodeAt(0))
}

let synced = false

export function usePush() {
  const supported = ref(false)
  const permission = ref<NotificationPermission>("default")
  const subscribed = ref(false)
  const busy = ref(false)
  const error = ref("")
  async function refresh() {
    supported.value = typeof window !== "undefined" && "serviceWorker" in navigator && "PushManager" in window && "Notification" in window
    if (!supported.value) return
    permission.value = Notification.permission
    try {
      const reg = await navigator.serviceWorker.ready
      const sub = await reg.pushManager.getSubscription()
      subscribed.value = Boolean(sub) && permission.value === "granted"
      // The phone's registration follows whoever is signed in on it: tell the server once per app start.
      if (sub && subscribed.value && !synced) {
        synced = true
        api("/api/v1/tenant/push/subscribe", { method: "POST", body: sub.toJSON() }).catch(() => {})
      }
    } catch {
      subscribed.value = false
    }
  }
  onMounted(refresh)

  // One tap: the phone asks "Cho phép thông báo?", then this device is registered and a first notification arrives.
  async function enable() {
    error.value = ""
    if (!supported.value || busy.value) return
    busy.value = true
    try {
      const answer = await Notification.requestPermission()
      permission.value = answer
      if (answer !== "granted") return
      const res = await api<{ data: { public_key: string } }>("/api/v1/tenant/push")
      const reg = await navigator.serviceWorker.ready
      let sub = await reg.pushManager.getSubscription()
      if (!sub) sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(res.data.public_key) })
      await api("/api/v1/tenant/push/subscribe", { method: "POST", body: { ...sub.toJSON(), test: true } })
      subscribed.value = true
    } catch (e) {
      error.value = e instanceof Error ? e.message : "Không bật được thông báo"
    } finally {
      busy.value = false
    }
  }
  return { supported, permission, subscribed, busy, error, enable, refresh }
}
