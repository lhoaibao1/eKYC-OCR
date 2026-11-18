<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import type { ColumnDef } from "@tanstack/vue-table"
import { format, subDays } from "date-fns"
import { api } from "~/lib/api/client"
import { formatMinor } from "~/lib/format/money"
import type { SelectOption } from "~/components/ui/Select.vue"

// Báo cáo nguồn (owner, 2026-11-18: "Cần thêm trường báo cáo để biết link đó hoặc báo cáo UTM để thu thập các trường
// như sub"): clicks grouped by one field the link carried — UTM, sub, the site that sent them, the link itself —
// with the orders that came of them. GET /api/v1/clicks/sources. Members see their own clicks only.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })

const dims: SelectOption[] = [
  { value: "utm_source", label: "UTM source" },
  { value: "utm_medium", label: "UTM medium" },
  { value: "utm_campaign", label: "UTM campaign" },
  { value: "utm_content", label: "UTM content" },
  { value: "utm_term", label: "UTM term" },
  { value: "sub1", label: "Sub1" },
  { value: "sub2", label: "Sub2" },
  { value: "sub3", label: "Sub3" },
  { value: "sub4", label: "Sub4" },
  { value: "sub5", label: "Sub5" },
  { value: "source", label: "Nguồn (trang dẫn tới)" },
  { value: "link", label: "Link" },
  { value: "campaign", label: "Chiến dịch" },
  { value: "publisher", label: "Publisher" },
  { value: "device", label: "Thiết bị" },
]
const by = ref("utm_source")
const from = ref(format(subDays(new Date(), 29), "yyyy-MM-dd"))
const to = ref(format(new Date(), "yyyy-MM-dd"))
const campaign = ref("")
const names = useNetworkNames()
const campaignOptions = computed<SelectOption[]>(() => [{ value: "", label: "Tất cả chiến dịch" }, ...(names.campaigns.data.value?.data ?? []).map((c) => ({ value: c.id, label: c.name }))])

type Group = { value: string; clicks: number; ips: number; orders: number; approved: number; commission: number }
const path = computed(() => `/api/v1/clicks/sources?${new URLSearchParams({ by: by.value, from: from.value, to: to.value, campaign: campaign.value })}`)
const q = useQuery({ queryKey: [path], queryFn: () => api<{ data: { groups: Group[]; clicks: number } }>(path.value) })
const label = computed(() => dims.find((d) => d.value === by.value)?.label ?? "")
const rows = computed(() => (q.data.value?.data.groups ?? []).map((g) => {
  const value = by.value === "campaign" ? names.campaign(g.value) : g.value || (by.value === "source" ? "(mở link trực tiếp)" : "(trống)")
  return { ...g, value, rate: g.clicks ? Math.round((g.orders / g.clicks) * 10000) / 100 : 0 }
}) as Record<string, unknown>[])
const totals = computed(() => (q.data.value?.data.groups ?? []).reduce((t, g) => ({ clicks: t.clicks + g.clicks, orders: t.orders + g.orders, approved: t.approved + g.approved, commission: t.commission + g.commission }), { clicks: 0, orders: 0, approved: 0, commission: 0 }))
const num = (v: unknown) => Number(v ?? 0).toLocaleString("vi-VN")
const columns = computed(() => [
  { accessorKey: "value", header: label.value },
  { accessorKey: "clicks", header: "Click", cell: (i: { getValue: () => unknown }) => num(i.getValue()) },
  { accessorKey: "ips", header: "IP khác nhau", cell: (i: { getValue: () => unknown }) => num(i.getValue()) },
  { accessorKey: "orders", header: "Đơn", cell: (i: { getValue: () => unknown }) => num(i.getValue()) },
  { accessorKey: "rate", header: "Tỷ lệ ra đơn", cell: (i: { getValue: () => unknown }) => `${Number(i.getValue()).toLocaleString("vi-VN")}%` },
  { accessorKey: "approved", header: "Đơn đã duyệt", cell: (i: { getValue: () => unknown }) => num(i.getValue()) },
  { accessorKey: "commission", header: "Hoa hồng đơn đã duyệt", cell: (i: { getValue: () => unknown }) => formatMinor(Number(i.getValue() ?? 0)) },
] as unknown as ColumnDef<Record<string, unknown>, unknown>[])
</script>

<template>
  <div class="grid gap-4">
    <PageHeader eyebrow="Báo cáo" title="Báo cáo nguồn" description="Gộp lượt click theo UTM, sub, trang dẫn tới hoặc link để biết nguồn nào ra đơn. Chỉ tính đơn gắn được với lượt click." />
    <section class="nova-card src-filters">
      <label><span>Gộp theo</span><Select v-model="by" :options="dims" /></label>
      <label><span>Khoảng ngày click</span><DateRangePicker v-model:from="from" v-model:to="to" /></label>
      <label><span>Chiến dịch</span><Select v-model="campaign" :options="campaignOptions" /></label>
    </section>
    <section class="src-totals">
      <div><small>Click</small><b>{{ num(totals.clicks) }}</b></div>
      <div><small>Đơn từ click</small><b>{{ num(totals.orders) }}</b></div>
      <div><small>Đơn đã duyệt</small><b>{{ num(totals.approved) }}</b></div>
      <div><small>Hoa hồng đơn đã duyệt</small><b>{{ formatMinor(totals.commission) }}</b></div>
    </section>
    <DataTable :rows="rows" :columns="columns" :loading="q.isPending.value" :export-name="`Báo cáo nguồn - ${label}`" empty-title="Chưa có lượt click" empty-body="Không có lượt click nào trong khoảng ngày và chiến dịch này." />
  </div>
</template>

<style scoped>
.src-filters { display: flex; flex-wrap: wrap; gap: 14px; padding: 14px 16px; align-items: flex-end; }
.src-filters label { display: grid; gap: 6px; min-width: 220px; font-size: 13px; }
.src-filters label > span { color: var(--color-muted, #64748b); font-weight: 600; }
.src-totals { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 12px; }
.src-totals > div { border: 1px solid var(--color-border, #e2e8f0); border-radius: 14px; padding: 12px 14px; background: var(--color-surface, #fff); display: grid; gap: 4px; }
.src-totals small { color: var(--color-muted, #64748b); font-size: 12px; }
.src-totals b { font-size: 20px; }
@media (max-width: 760px) { .src-totals { grid-template-columns: repeat(2, minmax(0, 1fr)); } .src-filters label { min-width: 100%; } }
</style>
