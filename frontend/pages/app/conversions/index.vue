<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import { shortId, statusBadge } from "~/lib/affiliate/present"
import { conversionStatuses } from "~/lib/options"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const names = useNetworkNames()
const columns = [
  { accessorKey: "id", header: "Chuyển đổi", cell: (info: { getValue: () => unknown }) => shortId(info.getValue()) },
  { accessorKey: "external_order_id", header: "Mã đơn" },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) },
  { id: "advertiser", header: "Nhà quảng cáo", accessorFn: (row: Record<string, unknown>) => names.advertiserForProject(row.project_id) },
  { accessorKey: "sale_amount", header: "Giá trị đơn", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "advertiser_payout", header: "Chi trả nhà quảng cáo", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "publisher_commission", header: "Hoa hồng Publisher", cell: (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0) },
  { accessorKey: "status", header: "Trạng thái", cell: (info: { getValue: () => unknown }) => statusBadge(info.getValue()) },
  { accessorKey: "created_at", header: "Tạo lúc", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
]
</script>
<template>
  <RecordPage
    title="Chuyển đổi"
    module="conversions"
    path="/api/v1/conversions"
    :columns="columns"
    description="Chờ xử lý, tạm giữ, đã duyệt, từ chối, đã hủy và đã trả được giữ riêng. Mã click và thời điểm duyệt không có trong danh sách này, nên không thêm cột trống."
    search
    date-field="created_at"
    :status-options="conversionStatuses"
    campaigns
    publishers
  />
</template>
