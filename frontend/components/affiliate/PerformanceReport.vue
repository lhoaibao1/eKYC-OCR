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
    <DataTable :export-name="title" :rows="grouped as Record<string, unknown>[]" :columns="columns" :loading="conversions.isPending.value" :error="conversions.isError.value ? 'Không tải được nguồn báo cáo.' : ''" empty-title="Chưa có dữ liệu" empty-body="Không có dòng nào khớp bộ lọc." />
  </div>
</template>
