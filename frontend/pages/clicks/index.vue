<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport()
const phone = usePhone()
const names = useNetworkNames()
// Báo cáo Click (owner, 2026-10-11): time, click code, campaign, device, IP and how the click came.
const { feature } = useFeatures()
const shown: [string, string][] = [
  ["link", "Link"], ["source", "Nguồn (trang dẫn tới)"], ["sub1", "Sub1"], ["utm_source", "UTM source"], ["utm_campaign", "UTM campaign"],
  ["order", "Mã đơn"], ["order_status", "Trạng thái đơn"],
]
const hidden: [string, string][] = [
  ["sub2", "Sub2"], ["sub3", "Sub3"], ["sub4", "Sub4"], ["sub5", "Sub5"], ["utm_medium", "UTM medium"], ["utm_content", "UTM content"],
  ["utm_term", "UTM term"], ["referer", "Địa chỉ trang dẫn tới"],
]
const sourceColumns = [
  ...shown.map(([key, header]) => ({ accessorKey: key, header, meta: { added: "2026-11-18" } })),
  ...hidden.map(([key, header]) => ({ accessorKey: key, header, meta: { optional: true } })),
]
const columns = computed(() => [
  { accessorKey: "occurred_at", header: "Thời gian", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "click_id", header: "Mã click" },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => String(row.publisher_name || "") || "—", meta: { added: "2026-10-11" } },
  { accessorKey: "device", header: "Loại thiết bị" },
  { accessorKey: "ip", header: "IP" },
  { accessorKey: "via", header: "Hình thức" },
  // Owner, 2026-11-18 ("báo cáo click nó cũng chả có gì"): the link, where the click came from, the subs / UTM it
  // carried and the order it led to. The rarer fields start hidden (column chooser).
  ...(feature("bao_cao_nguon") ? sourceColumns : []),
])
</script>
<template>
  <MobileReport v-if="phone" kind="clicks" />
  <template v-else>
  <RecordPage :export-extra="lineExport"
    title="Lượt click"
    module="clicks"
    path="/api/v1/clicks"
    :columns="columns"
    description="Mỗi lượt bấm vào link: link nào, từ trang nào tới, sub và UTM gắn trên link, có ra đơn không. Thêm cột Sub2–Sub5, UTM medium / content / term ở nút Cột."
    search
    date-field="occurred_at"
    campaigns
    publishers
  />
  </template>
</template>
