<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const names = useNetworkNames()
const columns = [
  { accessorKey: "click_id", header: "Mã click" },
  { accessorKey: "occurred_at", header: "Thời điểm", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { accessorKey: "destination", header: "Trang đích" },
]
</script>
<template>
  <RecordPage
    title="Lượt click"
    module="clicks"
    path="/api/v1/clicks"
    :columns="columns"
    description="Lưu lượng từ chuyển hướng theo dõi. Danh sách trả về mã click, thời điểm, Publisher, chiến dịch và trang đích. Referrer, sub ID, UTM, thiết bị và IP không có trong danh sách này, nên không được điền thêm."
    search
    date-field="occurred_at"
    campaigns
    publishers
  />
</template>
