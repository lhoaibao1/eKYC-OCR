<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { statusBadge } from "~/lib/affiliate/present"
import { formatMinor } from "~/lib/format/money"
import { conversionStatuses } from "~/lib/options"

const orderStatuses = useOrderStatuses()
const props = defineProps<{ title: string; group: "campaign" | "publisher" | "conversion" | "revenue" }>()
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/conversions"),
})
const campaigns = useQuery({ queryKey: ["/api/v1/campaigns"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/campaigns") })
const publishers = useQuery({ queryKey: ["/api/v1/publishers"], queryFn: () => api<{ data: { id: string; name: string }[] }>("/api/v1/publishers") })
const { filters } = useQueryFilters()
const named = computed(() => {
  const campaign = new Map((campaigns.data.value?.data ?? []).map((row) => [row.id, row.name]))
  const publisher = new Map((publishers.data.value?.data ?? []).map((row) => [row.id, row.name]))
  return (conversions.data.value?.data ?? []).map((row) => ({
    ...row,
    campaign_name: campaign.get(String(row.campaign_id)) || String(row.campaign_id || "—"),
    publisher_name: publisher.get(String(row.publisher_id)) || String(row.publisher_id || "—"),
  })) as Record<string, unknown>[]
})
const rows = computed(() => named.value.filter((row) => {
  if (filters.value.status && String(row.status ?? "") !== filters.value.status) return false
  if (filters.value.campaign && String(row.campaign_id ?? "") !== filters.value.campaign) return false
  if (filters.value.publisher && String(row.publisher_id ?? "") !== filters.value.publisher) return false
  if (filters.value.project && String(row.project_id ?? "") !== filters.value.project) return false
  return true
}))
const grouped = computed(() => {
  if (props.group === "conversion") return rows.value
  const key = props.group === "publisher" ? "publisher_name" : "campaign_name"
  const map = new Map<string, { name: string; conversions: number; revenue: number; commission: number; advertiser_payout: number }>()
  for (const row of rows.value) {
    const name = String(row[key] || "—")
    const current = map.get(name) ?? { name, conversions: 0, revenue: 0, commission: 0, advertiser_payout: 0 }
    current.conversions += 1
    current.revenue += Number(row.sale_amount) || 0
    current.commission += Number(row.publisher_commission) || 0
    current.advertiser_payout += Number(row.advertiser_payout) || 0
    map.set(name, current)
  }
  return [...map.values()]
})
// Phone (concept N10, 2026-10-11): four totals and the top rows as bars, above the cards.
const phone = usePhone()
const totals = computed(() => {
  const r = rows.value
  const approved = r.filter((x) => x.status === "approved" || x.status === "paid").length
  return [
    { label: "Chuyển đổi", value: r.length.toLocaleString("vi-VN") },
    { label: "Đã duyệt", value: approved.toLocaleString("vi-VN"), tone: "#16a34a" },
    { label: "Doanh thu", value: formatMinor(r.reduce((n, x) => n + (Number(x.sale_amount) || 0), 0)) },
    { label: "Hoa hồng", value: formatMinor(r.reduce((n, x) => n + (Number(x.publisher_commission) || 0), 0)), tone: "var(--mx-violet, #7b4dff)" },
  ]
})
const top = computed(() => {
  if (props.group === "conversion") return []
  const list = [...(grouped.value as { name: string; conversions: number }[])].sort((a, b) => b.conversions - a.conversions).slice(0, 5)
  const max = Math.max(1, ...list.map((x) => x.conversions))
  return list.map((x) => ({ ...x, w: (x.conversions / max) * 100 }))
})
const barTones = ["#7b4dff", "#ff7a45", "#2f7bff", "#00a870", "#ff4d8d"]
const columns = computed(() => {
  if (props.group === "conversion") {
    return [
      { id: "external_order_id", header: "Mã đơn", accessorFn: (row: Record<string, unknown>) => row.partner_order_id || row.external_order_id },
      { accessorKey: "campaign_name", header: "Chiến dịch" },
      { accessorKey: "publisher_name", header: "Publisher" },
      { accessorKey: "status", header: "Trạng thái", cell: (info: { row: { original: Record<string, unknown> } }) => orderStatuses.badge(info.row.original) },
      { accessorKey: "sale_amount", header: "Doanh thu", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
      { accessorKey: "publisher_commission", header: "Hoa hồng", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
    ]
  }
  const label = props.group === "publisher" ? "Publisher" : "Chiến dịch"
  return [
    { accessorKey: "name", header: label },
    { accessorKey: "conversions", header: "Chuyển đổi" },
    { accessorKey: "revenue", header: "Doanh thu", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
    { accessorKey: "commission", header: "Hoa hồng", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
    { accessorKey: "advertiser_payout", header: "Chi trả Advertiser", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  ]
})
</script>
<template>
  <div class="grid gap-4">
    <div class="nova-pagehead">
    <PageHeader eyebrow="Báo cáo" :title="title" description="Lấy từ danh sách chuyển đổi đang có. Dòng chuyển đổi không có tên Advertiser, nên cột chi trả Advertiser là số tiền, không phải tên đoán." />
    </div>
    <FilterBar search :status-options="conversionStatuses" campaigns projects publishers />
    <template v-if="phone && conversions.data.value">
      <div class="pr-tiles">
        <div v-for="t in totals" :key="t.label" class="pr-tile"><small>{{ t.label }}</small><b :style="t.tone ? { color: t.tone } : undefined">{{ t.value }}</b></div>
      </div>
      <section v-if="top.length" class="pr-bars">
        <b>Theo số chuyển đổi</b>
        <div v-for="(x, i) in top" :key="x.name" class="pr-bar">
          <span><em>{{ x.name }}</em><strong>{{ x.conversions.toLocaleString("vi-VN") }}</strong></span>
          <i><u :style="{ width: `${x.w}%`, background: barTones[i % barTones.length] }" /></i>
        </div>
      </section>
    </template>
    <DataTable :export-name="title" :rows="grouped as Record<string, unknown>[]" :columns="columns" :loading="conversions.isPending.value" :error="conversions.isError.value ? 'Không tải được nguồn báo cáo.' : ''" empty-title="Chưa có dữ liệu" empty-body="Không có dòng nào khớp bộ lọc." />
  </div>
</template>
<style scoped>
.pr-tiles { display: grid; grid-template-columns: 1fr 1fr; gap: 10px; }
.pr-tile { display: grid; gap: 2px; padding: 12px 14px; border-radius: 18px; background: var(--mx-card, #fff); box-shadow: var(--mx-shadow); }
.pr-tile small { font-size: 12px; color: var(--mx-muted); }
.pr-tile b { font-size: 16px; font-weight: 900; color: var(--mx-text); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.pr-bars { display: grid; gap: 10px; padding: 14px 16px; border-radius: 22px; background: var(--mx-card, #fff); box-shadow: var(--mx-shadow); }
.pr-bars > b { font-size: 14px; color: var(--mx-text); }
.pr-bar span { display: flex; justify-content: space-between; gap: 10px; font-size: 13px; }
.pr-bar em { font-style: normal; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--mx-text); }
.pr-bar strong { color: var(--mx-text); }
.pr-bar i { display: block; height: 8px; margin-top: 5px; border-radius: 4px; background: color-mix(in srgb, var(--mx-muted) 14%, transparent); }
.pr-bar u { display: block; height: 8px; border-radius: 4px; }
</style>
