<script setup lang="ts">
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"
import { h } from "vue"
import { Badge, NuxtLink } from "#components"
import { statusTone, statusBadge } from "~/lib/affiliate/present"
import { conversionStatuses } from "~/lib/options"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
const lineExport = useLineExport()
const phone = usePhone()
const orderStatuses = useOrderStatuses()
const names = useNetworkNames()
const leadColumns = useLeadFieldColumns("/api/v1/conversions")
// Fixed report frame (owner, 2026-10-01). Advertiser payout and the partner's lead fields stay in the column
// chooser ("Cột") to add later.
// Bấm Trans_id: chi tiết đơn; bấm Publisher: trang thành viên — only for whoever may see members (owner, 2026-10-23).
const openOrder = ref<Record<string, unknown> | null>(null)
const { can } = useAccess()
const money = (info: { getValue: () => unknown }) => formatMinor(Number(info.getValue()) || 0)
const cut = (info: { getValue: () => unknown }) => (Number(info.getValue()) ? formatMinor(Number(info.getValue())) : "—")
const roleCode = computed(() => String((useTenantStore().context as { role_code?: string } | null)?.role_code || ""))
const lineCuts = computed(() => ({
  tl: can("members.read") && roleCode.value !== "publisher",
  am: can("members.read") && roleCode.value !== "team_lead" && roleCode.value !== "publisher",
}))
const columns = computed(() => [
  { accessorKey: "created_at", header: "Ngày phát sinh", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "updated_at", header: "Ngày cập nhật", cell: (info: { getValue: () => unknown }) => formatStamp(info.getValue()) },
  { accessorKey: "approved_on", header: "Ngày duyệt / GN", cell: (info: { getValue: () => unknown }) => (info.getValue() ? formatStamp(info.getValue()) : "—"), meta: { optional: true } },
  { id: "external_order_id", header: "Trans_id", accessorFn: (row: Record<string, unknown>) => row.partner_order_id || row.external_order_id,
    cell: (info: { row: { original: Record<string, unknown> }; getValue: () => unknown }) => h("button", { type: "button", class: "od-open od-id", title: `${String(info.getValue() || "")} · bấm để xem chi tiết`, onClick: () => { openOrder.value = info.row.original } }, String(info.getValue() || "—")) },
  { id: "id", accessorFn: (row: Record<string, unknown>) => row.partner_conversion_id || row.id, header: "conversion_id", cell: (info: { getValue: () => unknown }) => h("span", { class: "font-mono text-xs od-id", title: String(info.getValue() ?? "") }, String(info.getValue() ?? "")) },
  { id: "campaign", header: "Chiến dịch", accessorFn: (row: Record<string, unknown>) => names.campaign(row.campaign_id) },
  // Sản phẩm (owner, 2026-10-23: FE's AppType — NTB / Topup / Xsell) stays in the frame.
  { id: "lf_product", header: "Sản phẩm", accessorFn: (row: Record<string, unknown>) => (row.fields as Record<string, string> | undefined)?.product || "" },
  { id: "publisher", header: "Publisher", accessorFn: (row: Record<string, unknown>) => names.publisher(row.publisher_id),
    cell: (info: { row: { original: Record<string, unknown> }; getValue: () => unknown }) => info.row.original.publisher_id && can("publishers.read")
      ? h(NuxtLink, { to: `/user_manager/members/${info.row.original.publisher_id}`, class: "od-open" }, () => String(info.getValue() || "—"))
      : String(info.getValue() || "—") },
  { id: "advertiser", header: "Adv", accessorFn: (row: Record<string, unknown>) => names.advertiserForProject(row.project_id) },
  { accessorKey: "sale_amount", header: "Giá trị đơn", cell: money },
  { accessorKey: "publisher_commission", header: "Hoa hồng", cell: money },
  // Hoa hồng TL / AM (owner, 2026-10-29): what the member's TeamLead and AM earn on the order, from Khoán hoa hồng
  // (backend/server/line_cuts.go). A TeamLead sees only their own column; members see neither.
  ...(lineCuts.value.tl ? [{ accessorKey: "tl_commission", header: "Hoa hồng TL", cell: cut }] : []),
  ...(lineCuts.value.am ? [{ accessorKey: "am_commission", header: "Hoa hồng AM", cell: cut }] : []),
  { id: "status", accessorFn: (row: Record<string, unknown>) => orderStatuses.label(row.biz_status) || row.status, header: "Trạng thái", cell: (info: { row: { original: Record<string, unknown> } }) => orderStatuses.badge(info.row.original) },
  { accessorKey: "advertiser_payout", header: "Chi trả Advertiser", cell: money, meta: { optional: true } },
  ...leadColumns.value.filter((c) => c.id !== "lf_product").map((c) => ({ ...c, meta: { optional: true } })),
])
</script>
<template>
  <MobileOrders v-if="phone" />
  <RecordPage :export-extra="lineExport"
    v-else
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
  <OrderDetailDialog v-if="!phone" :order="openOrder" @close="openOrder = null" />
</template>
<style>
.od-open { padding: 0; border: 0; background: none; color: var(--hub-accent, #6d4aff); font: inherit; font-weight: 600; cursor: pointer; text-align: left; }
/* Long ids are cut with "…" (owner, 2026-10-23: "gọn lại"); the full id is in the tooltip and the detail. */
.od-id { display: inline-block; max-width: 130px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; vertical-align: middle; }
.od-open:hover { text-decoration: underline; text-underline-offset: 3px; }
</style>
