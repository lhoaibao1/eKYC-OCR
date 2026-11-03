import { useQuery } from "@tanstack/vue-query"
import { h } from "vue"
import { Badge } from "#components"
import { statusBadge, statusTone } from "~/lib/affiliate/present"
import { api } from "~/lib/api/client"

// The unit's order statuses (Cài đặt → Trạng thái đơn), each counted as a money state.
export type OrderStatus = { key: string; label: string; base: string; color: string }
export const orderStatusKey = ["/api/v1/tenant/order-statuses"]
// The colours a unit status can take (Cài đặt → Trạng thái đơn), as drawn everywhere the status shows.
export const statusColorHex: Record<string, string> = {
  blue: "#2563eb", sky: "#0284c7", teal: "#0d9488", green: "#16a34a", amber: "#d97706", orange: "#ea580c",
  red: "#dc2626", pink: "#db2777", violet: "#7c3aed", indigo: "#4f46e5", gray: "#6b7280",
}
export const baseStatusLabels: Record<string, string> = { pending: "Chờ xử lý", hold: "Tạm giữ (chờ đối soát)", approved: "Ghi hoa hồng (đã đối soát)", rejected: "Từ chối", cancelled: "Hủy" }

export function useOrderStatuses() {
  const q = useQuery({ queryKey: orderStatusKey, queryFn: () => api<{ data: { statuses: OrderStatus[]; defaults: OrderStatus[] } }>("/api/v1/tenant/order-statuses"), staleTime: 60_000 })
  const list = computed(() => q.data.value?.data.statuses ?? [])
  // Options for a partner → unit status map: the unit's statuses, plus any bare money state already saved.
  const options = computed(() => list.value.map((s) => ({ value: s.key, label: `${s.label} · ${baseStatusLabels[s.base]?.split(" (")[0] ?? s.base}` })))
  const label = (key: unknown) => list.value.find((s) => s.key === key)?.label ?? ""
  const color = (key: unknown) => list.value.find((s) => s.key === key)?.color ?? ""
  // A status cell for an order row: the unit's own status in the colour chosen for it (owner, 2026-10-24: "màu sắc
  // trạng thái sao t k chỉnh được" — the cell used the money state's colour), else the money state.
  const badge = (row: Record<string, unknown>) => {
    const name = label(row.biz_status)
    const hex = statusColorHex[color(row.biz_status)]
    if (name && hex) return h("span", { class: "st-chip", style: { "--tone": hex } }, name)
    return name ? h(Badge, { tone: statusTone(String(row.status ?? "")) }, () => name) : statusBadge(row.status)
  }
  const filterOptions = computed(() => list.value.map((s) => ({ value: s.key, label: s.label })))
  return { query: q, list, options, label, color, badge, filterOptions }
}
