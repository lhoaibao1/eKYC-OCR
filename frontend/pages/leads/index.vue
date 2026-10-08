<script setup lang="ts">
import { h } from "vue"
import { Badge } from "#components"
import { statusTone, statusBadge } from "~/lib/affiliate/present"
import { conversionStatuses } from "~/lib/options"
import { formatStamp } from "~/lib/format/date"
import LeadProcessDialog from "~/components/affiliate/LeadProcessDialog.vue"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const orderStatuses = useOrderStatuses()
const names = useNetworkNames()
const leadColumns = useLeadFieldColumns("/api/v1/leads")
const { can } = useAccess()
// "Xử lý lead" — only for people given the permission (owner, 2026-10-03).
const processing = ref<Record<string, unknown> | null>(null)
const processOpen = ref(false)
function processLead(row: Record<string, unknown>) {
  processing.value = row
  processOpen.value = true
}
const columns = computed(() => [
  { id: "external_order_id", header: "Mã đơn", accessorFn: (row: Record<string, unknown>) => row.partner_order_id || row.external_order_id },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  ...leadColumns.value,
  { id: "status", accessorFn: (row: Record<string, unknown>) => orderStatuses.label(row.biz_status) || row.status, header: "Trạng thái", cell: (info: { row: { original: Record<string, unknown> } }) => orderStatuses.badge(info.row.original) },
  { accessorKey: "publisher_commission", header: "Hoa hồng Publisher" },
  { accessorKey: "created_at", header: "Tạo lúc", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  ...(can("leads.manage") ? [{ id: "process", header: "", enableSorting: false, cell: (info: { row: { original: Record<string, unknown> } }) => h("button", { type: "button", class: "text-accent", onClick: () => processLead(info.row.original) }, "Xử lý") }] : []),
])
</script>
<template>
  <RecordPage title="Lead" description="Các lead đã được duyệt (đã duyệt hoặc đã trả). Đơn đang chờ hay bị từ chối xem ở Đơn hàng." module="leads" path="/api/v1/leads" :columns="columns" nowrap search :status-options="orderStatuses.filterOptions.value" date-field="created_at" campaigns />
  <LeadProcessDialog v-model:open="processOpen" :lead="processing" />
</template>
