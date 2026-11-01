<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport()
const phone = usePhone()
const names = useNetworkNames()
// Báo cáo Click (owner, 2026-10-11): exactly these columns — time, click code, campaign, device, IP and how the
// click came (the name the member gave the link, e.g. Facebook, Zalo nhóm).
const columns = [
  { accessorKey: "occurred_at", header: "Thời gian", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "click_id", header: "Mã click" },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => String(row.publisher_name || "") || "—", meta: { added: "2026-10-11" } },
  { accessorKey: "device", header: "Loại thiết bị" },
  { accessorKey: "ip", header: "IP" },
  { accessorKey: "via", header: "Hình thức" },
]
</script>
<template>
  <MobileReport v-if="phone" kind="clicks" />
  <template v-else>
  <RecordPage :export-extra="lineExport"
    title="Lượt click"
    module="clicks"
    path="/api/v1/clicks"
    :columns="columns"
    description="Mỗi lượt bấm vào link: thời gian, mã click, chiến dịch, publisher, thiết bị, IP và hình thức: Trực tiếp (mở link thẳng) hoặc Gián tiếp (bấm từ trang khác như Facebook, Google)."
    search
    date-field="occurred_at"
    campaigns
    publishers
  />
  </template>
</template>
