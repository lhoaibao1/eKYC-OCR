<script setup lang="ts">
import { h } from "vue"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import LeadProcessDialog from "~/components/affiliate/LeadProcessDialog.vue"

// Lead (owner, 2026-10-09; concept L4–L6): only the internal projects Lotte DS and SFinance TSA — the customers
// who filled our landing page through a member's link (LF-… / SF-…), every status, to be processed here; the same orders are in Đơn hàng too. The old
// Lead page (approved orders of every project) is gone. Phone and ID number come masked from the server except for
// the admin and the person assigned to the lead.
definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport("member_name")
const phone = usePhone()
const orderStatuses = useOrderStatuses()
const names = useNetworkNames()
const processing = ref<Record<string, unknown> | null>(null)
const processOpen = ref(false)
function processLead(row: Record<string, unknown>) {
  processing.value = row
  processOpen.value = true
}
const dob = (v: unknown) => (typeof v === "string" && /^\d{4}-\d{2}-\d{2}$/.test(v) ? v.split("-").reverse().join("/") : String(v ?? ""))
type Row = Record<string, unknown>
const cell = (fn: (r: Row) => unknown) => (info: { row: { original: Row } }) => fn(info.row.original)
const columns = computed(() => [
  { id: "process", header: "", enableSorting: false, cell: cell((r) => h("button", { type: "button", class: "text-accent", style: "font-weight:700", onClick: () => processLead(r) }, r.can_process || r.can_assign ? "Xử lý" : "Xem")) },
  { id: "code", header: "Mã lead", accessorFn: (r: Row) => r.lead_code || r.external_order_id },
  { id: "campaign", header: "Dự án", accessorFn: (r: Row) => names.campaign(r.campaign_id) },
  { accessorKey: "customer_name", header: "Khách hàng" },
  { id: "dob", header: "Ngày sinh", accessorFn: (r: Row) => dob(r.dob) },
  { accessorKey: "id_number", header: "CCCD" },
  { accessorKey: "customer_phone", header: "SĐT" },
  { accessorKey: "customer_type_label", header: "Loại KH" },
  { accessorKey: "province", header: "Tỉnh / thành" },
  { id: "loan", header: "Số tiền vay", accessorFn: (r: Row) => Number(r.loan_amount) || 0, cell: cell((r) => formatMinor(r.loan_amount)) },
  { id: "term", header: "Thời hạn", accessorFn: (r: Row) => Number(r.loan_term) || 0, cell: cell((r) => (r.loan_term ? `${r.loan_term} tháng` : "")) },
  { accessorKey: "member_name", header: "Thành viên" },
  { id: "assignee", header: "Phân công", accessorFn: (r: Row) => r.assignee_name || "" },
  { id: "status", accessorFn: (r: Row) => orderStatuses.label(r.biz_status) || r.status, header: "Trạng thái", cell: cell((r) => orderStatuses.badge(r)) },
  { accessorKey: "created_at", header: "Thời gian", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
])
</script>
<template>
  <MobileLeads v-if="phone" @process="processLead" />
  <RecordPage :export-extra="lineExport" v-else title="Lead" description="Khách để lại thông tin qua landing page của Lotte DS và SFinance TSA, theo từng link. Lead cũng hiện trong Đơn hàng. SĐT và CCCD đầy đủ chỉ admin và người được phân công thấy." module="leads" path="/api/v1/leads" :columns="columns" nowrap search :status-options="orderStatuses.filterOptions.value" date-field="created_at" campaigns table-key="intake-leads">
  </RecordPage>
  <LeadProcessDialog v-model:open="processOpen" :lead="processing" />
</template>
