<script setup lang="ts">
import { h } from "vue"
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { toast } from "~/stores/toast"
import { feDocOrder, feShown } from "~/lib/affiliate/feFields"

// Báo cáo → Lead FE Credit (owner, 2026-10-02): leads of the deeplink partners (FE Credit via HTFN), apart from
// the orders report. Every field the partner sends is a column under its own name (not translated), in the order
// of the HTFN document, then any other field it sends. A project joins this report from its tab "Cài đặt & link".
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport()
const phone = usePhone()
type Row = Record<string, unknown> & { fe?: Record<string, string> }
const path = "/api/v1/deeplink-leads"
const list = useQuery({ queryKey: [path], queryFn: () => api<{ data: Row[] }>(path) })

// The columns are exactly the "Field reference" of the HTFN document (lead detail), in its order, shown whether a
// lead has the value yet or not (owner, 2026-10-02). Fields the partner sends beyond it follow, in the chooser.
const docOrder = feDocOrder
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
const shown = feShown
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
  // Who the lead belongs to (owner, 2026-10-10): the member it was matched to by agent code.
  { id: "publisher", header: "Publisher", accessorFn: (row: Row) => String(row.publisher_name || "") || "—", meta: { added: "2026-10-10" } },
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
  <MobileReport v-if="phone" kind="fe" />
  <template v-else>
  <RecordPage :export-extra="lineExport"
    title="Lead FE Credit"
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
</template>
<style scoped>
/* Field names exactly as the partner sends them: no upper-casing of the headers. */
:deep(.nova-table thead th) { text-transform: none !important; letter-spacing: 0 !important; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
</style>
