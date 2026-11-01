<script setup lang="ts">
import { useQuery } from "@tanstack/vue-query"
import { api } from "~/lib/api/client"
import { payoutBadge, payoutLabel, shortId, statusBadge } from "~/lib/affiliate/present"
import { formatStamp } from "~/lib/format/date"
import { formatMinor } from "~/lib/format/money"

definePageMeta({ layout: "tenant", middleware: ["tenant"] })
// Commission is no longer booked from approved orders (owner, 2026-10-11): a member's commission is what the owner
// uploads per period, shown in Ví. This page — the old estimate by order price — is for those who manage payouts.
const { can } = useAccess()
if (!can("payments.manage")) navigateTo("/payment/wallet", { replace: true })
const phone = usePhone()
const names = useNetworkNames()
const earnings = useQuery({
  queryKey: ["/api/v1/finance/earnings"],
  queryFn: () => api<{ data: Record<string, unknown>[] }>("/api/v1/finance/earnings"),
})
const conversions = useQuery({
  queryKey: ["/api/v1/conversions"],
  queryFn: () => api<{ data: { id: string; campaign_id?: string; external_order_id?: string; status?: string; publisher_id?: string; advertiser_payout?: number; publisher_commission?: number }[] }>("/api/v1/conversions"),
})
const campaigns = useQuery({
  queryKey: ["/api/v1/campaigns"],
  queryFn: () => api<{ data: { id: string; name: string; commission: unknown }[] }>("/api/v1/campaigns"),
})
function conversionOf(id: unknown) {
  return conversions.data.value?.data.find((row) => row.id === String(id ?? ""))
}
function campaignOf(id: unknown) {
  return campaigns.data.value?.data.find((row) => row.id === String(id ?? ""))
}
// Per campaign, from the orders themselves (owner, 2026-10-01: commission showed 0 đ while orders were not yet
// matched to a member): what the partner pays, the members' share at the campaign's price, and how much of it
// has been recorded as bonus. Only approved (and paid) orders count (owner, 2026-10-07: orders not approved were
// in the totals).
const summary = computed(() => {
  const out = new Map<string, { name: string; rule: unknown; orders: number; partner: number; publisher: number; unassigned: number; recorded: number }>()
  for (const c of conversions.data.value?.data ?? []) {
    if (c.status !== "approved" && c.status !== "paid") continue
    const camp = campaignOf(c.campaign_id)
    const key = String(c.campaign_id ?? "")
    const cur = out.get(key) ?? { name: camp?.name || "—", rule: camp?.commission, orders: 0, partner: 0, publisher: 0, unassigned: 0, recorded: 0 }
    cur.orders++
    cur.partner += Number(c.advertiser_payout) || 0
    cur.publisher += Number(c.publisher_commission) || 0
    if (!c.publisher_id) cur.unassigned += Number(c.publisher_commission) || 0
    out.set(key, cur)
  }
  for (const e of earnings.data.value?.data ?? []) {
    const cur = out.get(String(e.campaign_id ?? conversionOf(e.conversion_id)?.campaign_id ?? ""))
    if (cur) cur.recorded += Number(e.amount) || 0
  }
  return [...out.values()].sort((a, b) => b.partner - a.partner)
})
// The API already joins each commission with its order (campaign, order code, order date, approval date).
const rows = computed(() =>
  (earnings.data.value?.data ?? []).map((row) => ({
    ...row,
    campaign_name: String(row.campaign_name || "—"),
    order_id: String(row.order_id || shortId(row.conversion_id)),
    kind_label: row.kind === "share" ? "Chênh lệch nhánh" : "Hoa hồng đơn",
  })),
)
</script>
<template>
  <MobileCommission v-if="phone && can('payments.manage')" />
  <div v-else class="grid gap-4">
    <div class="nova-pagehead">
    <PageHeader eyebrow="Hoa hồng" title="Hoa hồng Publisher" description="Tạm tính theo giá khoán của đơn, KHÔNG vào ví và thành viên không thấy. Hoa hồng thật là file anh tải lên ở Thanh toán (theo kỳ)." />
    </div>
    <section class="nova-card p-4">
      <h2 class="mb-1 text-base font-semibold">Hoa hồng theo chiến dịch</h2>
      <p class="mb-3 text-sm text-muted">Chỉ tính đơn đã duyệt, theo giá khoán của từng người (chưa khoán thì giá chung của chiến dịch). “Chưa gán” là phần của đơn chưa khớp thành viên; “Đã ghi nhận” là bonus đã cộng cho thành viên.</p>
      <DataTable table-key="commission-summary" export-name="Hoa hồng theo chiến dịch"
        :rows="summary"
        :columns="[
          { accessorKey: 'name', header: 'Chiến dịch' },
          { accessorKey: 'rule', header: 'Giá Publisher', cell: (info) => payoutBadge(info.getValue(), 'publisher') },
          { accessorKey: 'orders', header: 'Đơn' },
          { accessorKey: 'partner', header: 'Đối tác trả', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
          { accessorKey: 'publisher', header: 'Hoa hồng Publisher', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
          { accessorKey: 'unassigned', header: 'Chưa gán thành viên', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
          { accessorKey: 'recorded', header: 'Đã ghi nhận', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        ]"
        :loading="conversions.isPending.value"
        empty-title="Chưa có đơn"
        empty-body="Chưa có đơn nào để tính hoa hồng."
      />
    </section>
    <h2 class="text-base font-semibold">Bonus đã ghi nhận cho thành viên</h2>
    <DataTable table-key="commission" export-name="Hoa hồng"
      :rows="rows"
      :columns="[
        { accessorKey: 'campaign_name', header: 'Chiến dịch' },
        { id: 'publisher', header: 'Publisher', accessorFn: (row) => names.publisher(row.publisher_id) },
        { accessorKey: 'order_id', header: 'Mã đơn' },
        { accessorKey: 'kind_label', header: 'Loại' },
        { accessorKey: 'part', header: 'Đợt', cell: (info) => (Number(info.getValue()) === 2 ? 'Đợt 2' : 'Đợt 1') },
        { accessorKey: 'rule', header: 'Quy tắc', cell: (info) => payoutBadge(info.getValue(), 'publisher') },
        { accessorKey: 'amount', header: 'Hoa hồng', cell: (info) => formatMinor(Number(info.getValue()) || 0) },
        { accessorKey: 'status', header: 'Trạng thái', cell: (info) => statusBadge(info.getValue()) },
        { accessorKey: 'ordered_at', header: 'Ngày đơn', cell: (info) => formatStamp(info.getValue()) },
        { accessorKey: 'approved_at', header: 'Duyệt lúc', cell: (info) => (info.getValue() ? formatStamp(info.getValue()) : '—') },
        { accessorKey: 'due_on', header: 'Đến hạn trả', cell: (info) => (!info.getValue() ? '—' : String(info.getValue()) >= '2999' ? 'Chờ chốt đối soát tháng' : String(info.getValue()).split('-').reverse().join('/')) }, // 2999-12-31: T+1 waiting for its statement (backend payout_plan_setting.go)
      ]"
      :loading="earnings.isPending.value"
      :error="earnings.isError.value ? 'Hoa hồng không có trong giấy phép này.' : ''"
      empty-title="Chưa có hoa hồng"
      empty-body="Chưa ghi nhận khoản hoa hồng nào."
    />
  </div>
</template>
