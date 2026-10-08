<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import { h } from "vue"
import { Badge } from "#components"
import { statusTone, statusBadge } from "~/lib/affiliate/present"
import { conversionStatuses } from "~/lib/options"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const orderStatuses = useOrderStatuses()
const names = useNetworkNames()
const leadColumns = useLeadFieldColumns("/api/v1/conversions")
// Fixed report frame (owner, 2026-10-01). Advertiser payout and the partner's lead fields stay in the column
// chooser ("Cột") to add later.
const money = (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0)
const columns = computed(() => [
  { accessorKey: "created_at", header: "Ngày phát sinh", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { id: "external_order_id", header: "Trans_id", accessorFn: (row: Record<string, unknown>) => row.partner_order_id || row.external_order_id },
  { id: "id", accessorFn: (row: Record<string, unknown>) => row.partner_conversion_id || row.id, header: "conversion_id", cell: (info: { getValue: () => unknown }) => h("span", { class: "font-mono text-xs", title: String(info.getValue() ?? "") }, String(info.getValue() ?? "")) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) },
  { id: "advertiser", header: "Adv", accessorFn: (row: Record<string, unknown>) => names.advertiserForProject(row.project_id) },
  { accessorKey: "sale_amount", header: "Giá trị đơn", cell: money },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: money },
  { id: "status", accessorFn: (row: Record<string, unknown>) => orderStatuses.label(row.biz_status) || row.status, header: "Trạng thái", cell: (info: { row: { original: Record<string, unknown> } }) => orderStatuses.badge(info.row.original) },
  { accessorKey: "advertiser_payout", header: "Chi trả Advertiser", cell: money, meta: { optional: true } },
  ...leadColumns.value.map((c) => ({ ...c, meta: { optional: true } })),
])
</script>
<template>
  <RecordPage
    title="Đơn hàng"
    module="conversions"
    path="/api/v1/conversions"
    :columns="columns"
    nowrap
    description="Đơn của mọi chiến dịch trong một bảng. Thêm cột (thông tin khách, chi trả Advertiser…) ở nút “Cột”."
    search
    date-field="created_at"
    :status-options="orderStatuses.filterOptions.value"
    campaigns
    publishers
  />
</template>
