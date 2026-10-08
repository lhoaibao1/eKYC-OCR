<script setup lang="ts">
import { h } from "vue"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"

// Báo cáo → Lead & Deeplink (owner, 2026-10-02): leads of the deeplink partners (FE Credit via HTFN), apart from
// the orders report. Every field the partner sends is a column under its own name (not translated), in the order
// of the HTFN document, then any other field it sends. A project joins this report from its tab "Cài đặt & link".
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
type Row = Record<string, unknown> & { fe?: Record<string, string> }
const path = "/api/v1/deeplink-leads"
const list = useQuery({ queryKey: [path], queryFn: () => api<{ data: Row[] }>(path) })

// The columns are exactly the "Field reference" of the HTFN document (lead detail), in its order, shown whether a
// lead has the value yet or not (owner, 2026-10-02). Fields the partner sends beyond it follow, in the chooser.
const docOrder = [
  "id", "trans_id", "lead_gen_id", "full_name", "phone_number", "nid", "dob", "email", "agent_code", "created_by", "created_at",
  "eligibility", "status", "status_label", "is_end_of_journey", "app_id", "app_type", "referral_code", "loan_amount", "tenor",
  "offer_amt", "cash_amt", "insurance_amt", "topup_amt", "deeplink", "sent_at", "expired_at", "is_expired",
  "feol_response_code", "feol_response_description", "remark", "status_histories",
]
const extraFields = computed(() => {
  const seen = new Set<string>()
  for (const r of list.data.value?.data ?? []) for (const k of Object.keys(r.fe ?? {})) seen.add(k)
  return [...seen].filter((k) => !docOrder.includes(k)).sort()
})
const fieldNames = computed(() => [...docOrder, ...extraFields.value])

async function copy(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast({ tone: "success", title: "Đã sao chép deeplink" })
  } catch {
    toast({ tone: "error", title: "Không sao chép được" })
  }
}
const fe = (row: Row, k: string) => row.fe?.[k] ?? ""
// Money fields arrive as "10000000.00": shown as whole đồng, 10.000.000.
const moneyFields = new Set(["loan_amount", "offer_amt", "cash_amt", "insurance_amt", "topup_amt"])
const vnd = new Intl.NumberFormat("vi-VN", { maximumFractionDigits: 0 })
const shown = (k: string, v: string) => {
  if (v === "") return "—"
  if (moneyFields.has(k) && v.trim() !== "" && !Number.isNaN(Number(v))) return vnd.format(Math.round(Number(v)))
  return v
}
// The status filter lists the partner's own statuses (owner, 2026-10-02), with their label and count.
const statusOptions = computed(() => {
  const count = new Map<string, { label: string; n: number }>()
  for (const r of list.data.value?.data ?? []) {
    const k = String(r.status_key ?? "(trống)")
    const cur = count.get(k) ?? { label: fe(r, "status_label"), n: 0 }
    cur.n++
    count.set(k, cur)
  }
  return [...count].sort((a, b) => b[1].n - a[1].n).map(([value, c]) => ({ value, label: `${value}${c.label && c.label !== "--" && c.label !== value ? ` — ${c.label}` : ""} (${c.n})` }))
})
const columns = computed(() => [
  ...fieldNames.value.map((k) => ({
    id: k, // the field name itself, so a saved column choice keeps matching
    header: k,
    accessorFn: (row: Row) => fe(row, k),
    cell: (info: { row: { original: Row } }) => shown(k, fe(info.row.original, k)),
    meta: docOrder.includes(k) ? undefined : { optional: true },
    ...(k === "deeplink"
      ? { cell: (info: { row: { original: Row } }) => (fe(info.row.original, k) ? h("button", { type: "button", class: "text-accent", onClick: () => copy(fe(info.row.original, k)) }, "Sao chép") : "—") }
      : {}),
  })),
])
</script>
<template>
  <RecordPage
    title="Lead & Deeplink"
    module="leads"
    :path="path"
    table-key="deeplink-leads"
    :columns="columns"
    description="Lead của đối tác luồng deeplink (FE Credit). Cột và trạng thái lấy nguyên theo đối tác gửi."
    search
    nowrap
    date-field="created_at"
    :status-options="statusOptions"
  />
</template>
<style scoped>
/* Field names exactly as the partner sends them: no upper-casing of the headers. */
:deep(.nova-table thead th) { text-transform: none !important; letter-spacing: 0 !important; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
</style>
